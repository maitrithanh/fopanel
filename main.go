// fopanel: a small, secure deploy panel in one file.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

var version = "dev"

type options struct{ data, listen, http, https, acmeURL, user string }

type Panel struct {
	ctx  context.Context
	opt  options
	st   *Store
	dir  dirs
	auth *Auth

	locks, logs, deploying, queues, cronBusy, certErr, active sync.Map

	procMu   sync.Mutex
	procs    map[string]*proc
	portMu   sync.Mutex
	nextPort int
	ctrMu    sync.Mutex
	ctrAt    time.Time
	ctr      map[string][2]int

	histMu sync.Mutex
	hist   []sample

	routeMu      sync.Mutex
	routes       atomic.Pointer[map[string]*route]
	transport    *http.Transport
	acme         *autocert.Manager
	selfCert     *tls.Certificate
	httpOK       atomic.Bool
	httpsOK      atomic.Bool
	siteErrs     sync.Map
	panelHandler http.Handler
}

const usage = `fopanel %s - a small deploy panel

  fopanel [serve]      run the panel in this terminal
  fopanel install      install as a service that starts with the machine
  fopanel uninstall    remove the service (apps and data stay)
  fopanel passwd       set a new random password for -user (admin if not given)
  fopanel unlock       same, and turn off its two-step login and the IP list;
                       creates an administrator if there is no such account
  fopanel version

Options (after the command):
`

func main() {
	cmd, args := "serve", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var o options
	fl := flag.NewFlagSet("fopanel", flag.ExitOnError)
	fl.StringVar(&o.data, "data", envOr("FOPANEL_DATA", defaultDataDir()), "data folder")
	fl.StringVar(&o.listen, "listen", ":9443", "panel address; 127.0.0.1:9443 hides it behind an SSH tunnel")
	fl.StringVar(&o.http, "http", ":80", "address for sites over HTTP")
	fl.StringVar(&o.https, "https", ":443", "address for sites over HTTPS")
	fl.StringVar(&o.acmeURL, "acme-url", "", "other ACME directory, e.g. Let's Encrypt staging")
	fl.StringVar(&o.user, "user", "admin", "account for passwd and unlock")
	fl.Usage = func() { fmt.Fprintf(fl.Output(), usage, version); fl.PrintDefaults() }
	fl.Parse(args)
	var err error
	if o.data, err = filepath.Abs(o.data); err != nil {
		log.Fatal(err)
	}
	switch cmd {
	case "serve":
		err = serve(o)
	case "install":
		err = install(o)
	case "uninstall":
		err = uninstallService()
	case "passwd":
		err = requestReset(o, false)
	case "unlock":
		err = requestReset(o, true)
	case "version":
		fmt.Println(version)
	default:
		fl.Usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal("fopanel: ", err)
	}
}

// ---- access reset: the command drops a file, the running panel picks it up ----

type reset struct {
	User   string `json:"user"`
	Hash   string `json:"hash"`
	Unlock bool   `json:"unlock"`
}

func requestReset(o options, unlock bool) error {
	d := dirs{o.data}
	if err := d.init(); err != nil {
		return err
	}
	st, err := openStore(d.p("state.json"))
	if err != nil {
		return err
	}
	if !reUser.MatchString(o.user) {
		return errors.New("invalid account name")
	}
	if len(st.s.Users) > 0 && st.s.Users[o.user] == nil && !unlock {
		return fmt.Errorf("no account named %s; accounts: %s", o.user, strings.Join(slices.Sorted(maps.Keys(st.s.Users)), ", "))
	}
	pw := randToken(15)
	h, err := hashPassword(pw)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(reset{o.user, h, unlock})
	if err := writeAtomic(d.p("reset.json"), b); err != nil {
		return err
	}
	fmt.Println("Account: ", o.user)
	fmt.Println("Password:", pw)
	return nil
}

func (p *Panel) applyReset() error {
	b, err := os.ReadFile(p.dir.p("reset.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	r := reset{User: "admin"}
	if err := json.Unmarshal(b, &r); err != nil || r.Hash == "" || !reUser.MatchString(r.User) {
		return errors.Join(errors.New("bad reset.json"), err)
	}
	err = p.st.update(func(s *State) error {
		u := s.Users[r.User]
		if u == nil {
			if len(s.Users) > 0 && !r.Unlock {
				return nil // removed since the command ran
			}
			u = &User{Name: r.User, Role: "admin", AllApps: true}
			s.Users[r.User] = u
		}
		u.Hash, u.MustChange = r.Hash, false
		if r.Unlock {
			u.TOTPSecret, s.Settings.AllowIPs = "", nil
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.audit("local", "access reset", r.User)
	return os.Remove(p.dir.p("reset.json"))
}

// ---- serving ----

func newPanel(ctx context.Context, o options) (*Panel, error) {
	p := &Panel{ctx: ctx, opt: o, dir: dirs{o.data}, procs: map[string]*proc{},
		nextPort: rand.IntN(10000)} // a random start keeps two panels on one machine apart
	if err := p.dir.init(); err != nil {
		return nil, err
	}
	var err error
	if p.st, err = openStore(p.dir.p("state.json")); err != nil {
		return nil, err
	}
	p.auth = newAuth(p.st)
	p.transport = http.DefaultTransport.(*http.Transport).Clone()
	p.transport.Proxy = nil
	p.transport.MaxIdleConnsPerHost = 32
	if err := p.setupTLS(); err != nil {
		return nil, err
	}
	p.rebuildRoutes()
	p.panelHandler = p.buildPanelHandler()
	return p, nil
}

func server(h http.Handler, t *tls.Config) *http.Server {
	return &http.Server{Handler: h, TLSConfig: t, ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		ErrorLog: log.New(quiet{}, "", 0)}
}

// quiet drops per-connection noise such as scanners failing the TLS handshake.
type quiet struct{}

func (quiet) Write(b []byte) (int, error) { return len(b), nil }

func serve(o options) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	p, err := newPanel(ctx, o)
	if err != nil {
		return err
	}
	if err := p.applyReset(); err != nil {
		return err
	}
	// Taking the panel port first also stops a second copy from sharing this data.
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return fmt.Errorf("panel address: %w", err)
	}
	if len(p.st.view().Users) == 0 {
		if err := requestReset(o, false); err != nil {
			return err
		}
		if err := p.applyReset(); err != nil {
			return err
		}
	}
	// Whatever an earlier crash left behind.
	os.RemoveAll(p.dir.p("tmp"))
	if err := p.dir.init(); err != nil {
		return err
	}

	panelSrv := server(p.panelHandler, p.panelTLS())
	fatal := make(chan error, 1)
	go func() { fatal <- panelSrv.ServeTLS(ln, "", "") }()
	srvs := []*http.Server{panelSrv}

	// A busy port 80 or 443 is reported in the panel, not a reason to die.
	site := func(name, addr string, ok *atomic.Bool, s *http.Server, run func(net.Listener) error) {
		if addr == "" {
			return
		}
		l, err := net.Listen("tcp", addr)
		if err != nil {
			p.siteErrs.Store(name, fmt.Sprintf("%s %s: %v", name, addr, err))
			log.Printf("sites over %s are off: %v", name, err)
			return
		}
		ok.Store(true)
		srvs = append(srvs, s)
		go run(l)
	}
	hs := server(p.acme.HTTPHandler(p.siteHandler(false)), nil)
	site("HTTP", o.http, &p.httpOK, hs, hs.Serve)
	ss := server(p.siteHandler(true), p.siteTLS())
	site("HTTPS", o.https, &p.httpsOK, ss, func(l net.Listener) error { return ss.ServeTLS(l, "", "") })

	log.Printf("fopanel %s, data in %s", version, o.data)
	log.Printf("open https://%s", showAddr(ln.Addr()))
	log.Printf("certificate SHA-256 %s", fingerprint(p.selfCert))

	for name, a := range p.st.view().Apps {
		if a.Stopped || a.Current == "" || (a.Kind != "process" && a.Kind != "worker") {
			continue // containers come back through their own restart policy
		}
		go func() {
			mu := p.lockFor(name)
			mu.Lock()
			defer mu.Unlock()
			if err := p.start(name); err != nil {
				p.appLog(name, "start failed: "+err.Error())
			}
		}()
	}
	go p.cronLoop()
	go p.sampleLoop()
	go func() {
		for range time.Tick(2 * time.Second) {
			if err := p.applyReset(); err != nil {
				log.Print(err)
			}
		}
	}()

	select {
	case err = <-fatal:
	case <-ctx.Done():
	}
	cancel()
	sctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	var wg sync.WaitGroup
	for _, s := range srvs {
		wg.Go(func() { s.Shutdown(sctx) })
	}
	wg.Wait()
	p.stopAll()
	return err
}

func showAddr(a net.Addr) string {
	t := a.(*net.TCPAddr)
	if !t.IP.IsUnspecified() {
		return t.String()
	}
	host := "localhost"
	for _, ip := range localIPs() {
		if ip.To4() != nil && !ip.IsLoopback() {
			host = ip.String()
			break
		}
	}
	return fmt.Sprintf("%s:%d", host, t.Port)
}

func (p *Panel) warnings() []string {
	out := []string{}
	p.siteErrs.Range(func(_, v any) bool { out = append(out, v.(string)); return true })
	return out
}
