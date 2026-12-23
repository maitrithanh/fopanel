package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

// ---- capped log files ----

type rotLog struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

const logMax = 5 << 20 // one live file plus one old one per app

func (l *rotLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil && l.size > logMax {
		l.f.Close()
		l.f = nil
		os.Rename(l.path, l.path+".1")
	}
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return len(b), nil // never block the app because logging failed
		}
		l.f = f
		if fi, err := f.Stat(); err == nil {
			l.size = fi.Size()
		}
	}
	n, _ := l.f.Write(b)
	l.size += int64(n)
	return len(b), nil
}

func (l *rotLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}

func (p *Panel) logFor(name string) *rotLog {
	v, _ := p.logs.LoadOrStore(name, &rotLog{path: p.dir.p("logs", name+".log")})
	return v.(*rotLog)
}

func (p *Panel) appLog(name, msg string) {
	fmt.Fprintf(p.logFor(name), "%s [fopanel] %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

// tailFile reads up to max bytes from off; off < 0 means the end of the file.
func tailFile(path string, off, max int64) ([]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if off > fi.Size() { // rotated since the last read
		off = 0
	}
	if off < 0 || fi.Size()-off > max {
		off = fi.Size() - max
		if off < 0 {
			off = 0
		}
	}
	b, err := io.ReadAll(io.NewSectionReader(f, off, max))
	return b, off + int64(len(b)), err
}

// ---- supervised processes ----

type proc struct {
	app      *App
	port     int
	mu       sync.Mutex
	cmd      *exec.Cmd
	started  time.Time
	restarts int
	running  bool
	stopCh   chan struct{}
	stopOnce sync.Once
	done     chan struct{}
	firstEnd chan struct{} // closed when the first run ends
}

func (p *Panel) spawn(a *App, release string, port int) *proc {
	pr := &proc{app: a, port: port, stopCh: make(chan struct{}), done: make(chan struct{}), firstEnd: make(chan struct{})}
	go pr.loop(p, release)
	return pr
}

func (pr *proc) loop(p *Panel, release string) {
	defer close(pr.done)
	log := p.logFor(pr.app.Name)
	delay, first := time.Second, true
	for {
		cmd := exec.Command(shellName, shellFlag, pr.app.Start)
		cmd.Dir = p.dir.release(pr.app.Name, release)
		cmd.Env = p.appEnv(pr.app, release, pr.port)
		cmd.Stdout, cmd.Stderr = log, log
		cmd.WaitDelay = 5 * time.Second
		prepCmd(cmd, pr.app.UID)
		cmd.Cancel = nil // no context here; stop() does the killing

		pr.mu.Lock()
		select {
		case <-pr.stopCh:
			pr.mu.Unlock()
			return
		default:
		}
		err := cmd.Start()
		pr.cmd, pr.started, pr.running = cmd, time.Now(), err == nil
		pr.mu.Unlock()
		if err == nil {
			err = cmd.Wait()
			killTree(cmd, true) // sweep children the main process left behind
		}
		pr.mu.Lock()
		pr.running = false
		ran := time.Since(pr.started)
		pr.mu.Unlock()
		if first {
			close(pr.firstEnd)
			first = false
		}
		select {
		case <-pr.stopCh:
			return
		default:
		}
		if ran > time.Minute {
			delay = time.Second
		}
		p.appLog(pr.app.Name, fmt.Sprintf("process ended (%v), restarting in %s", errText(err), delay))
		select {
		case <-pr.stopCh:
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, time.Minute)
		pr.mu.Lock()
		pr.restarts++
		pr.mu.Unlock()
	}
}

func errText(err error) string {
	if err == nil {
		return "exit 0"
	}
	return err.Error()
}

// stop asks nicely, then forces after 10 seconds. It returns once the process is gone.
func (pr *proc) stop() {
	pr.stopOnce.Do(func() { close(pr.stopCh) })
	kill := func(force bool) {
		pr.mu.Lock()
		defer pr.mu.Unlock()
		if pr.running {
			killTree(pr.cmd, force)
		}
	}
	kill(false)
	select {
	case <-pr.done:
	case <-time.After(10 * time.Second):
		kill(true)
		<-pr.done
	}
}

// waitReady succeeds when the port answers (or, with no port, when the
// process has stayed up for a few seconds).
func (pr *proc) waitReady(ctx context.Context, limit time.Duration) error {
	deadline := time.After(limit)
	if pr.app.Kind == "worker" {
		deadline = time.After(3 * time.Second)
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-pr.firstEnd:
			return bad("the process exited right after starting, check the app log")
		case <-deadline:
			if pr.app.Kind == "worker" {
				return nil
			}
			return bad("nothing answered on port %d within %s; the app must listen on $PORT", pr.port, limit)
		case <-tick.C:
			if pr.app.Kind == "worker" {
				continue
			}
			if c, err := net.DialTimeout("tcp", net.JoinHostPort("localhost", strconv.Itoa(pr.port)), time.Second); err == nil {
				c.Close()
				return nil
			}
		}
	}
}

// pickPort finds a free loopback port below the ephemeral range.
func (p *Panel) pickPort() (int, error) {
	p.portMu.Lock()
	defer p.portMu.Unlock()
	used := map[int]bool{}
	for _, a := range p.st.view().Apps {
		used[a.CurPort], used[a.Port] = true, true
	}
	for range 10000 {
		p.nextPort++
		port := 20000 + p.nextPort%10000
		if used[port] {
			continue
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		l.Close()
		return port, nil
	}
	return 0, bad("no free port between 20000 and 29999")
}

func (p *Panel) getProc(name string) *proc {
	p.procMu.Lock()
	defer p.procMu.Unlock()
	return p.procs[name]
}

func (p *Panel) setProc(name string, pr *proc) (old *proc) {
	p.procMu.Lock()
	defer p.procMu.Unlock()
	old = p.procs[name]
	if pr == nil {
		delete(p.procs, name)
	} else {
		p.procs[name] = pr
	}
	return old
}

func (p *Panel) stopAll() {
	p.procMu.Lock()
	defer p.procMu.Unlock()
	var wg sync.WaitGroup
	for _, pr := range p.procs {
		wg.Go(pr.stop)
	}
	wg.Wait()
}
