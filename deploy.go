package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const keepReleases = 4

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func (p *Panel) lockFor(name string) *sync.Mutex {
	v, _ := p.locks.LoadOrStore(name, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func (p *Panel) appEnv(a *App, release string, port int) []string {
	env := append(baseEnv(), "HOME="+p.dir.home(a.Name), "USER="+a.Name, "LOGNAME="+a.Name,
		"DATA_DIR="+p.dir.data(a.Name))
	if port != 0 {
		env = append(env, "PORT="+strconv.Itoa(port), "HOST=127.0.0.1")
	}
	for _, r := range a.Releases {
		if r.ID == release {
			env = append(env, "GIT_COMMIT="+r.Commit)
		}
	}
	for k, v := range a.Env {
		env = append(env, k+"="+v)
	}
	return env
}

func (p *Panel) makeAppDirs(a *App) error {
	if err := os.MkdirAll(p.dir.p("apps", a.Name, "releases"), 0o711); err != nil {
		return err
	}
	for _, d := range []string{p.dir.data(a.Name), p.dir.home(a.Name)} {
		_, err := os.Lstat(d)
		if err == nil {
			continue
		}
		if err := os.Mkdir(d, 0o700); err != nil {
			return err
		}
		if a.Kind == "compose" { // containers bring their own users
			if err := os.Chmod(d, 0o711); err != nil {
				return err
			}
		} else if err := chownTree(d, a.UID); err != nil {
			return err
		}
	}
	return nil
}

// ---- deploying ----

type source struct {
	zip string // path of an uploaded archive; empty means git or plugin
}

// deploy builds a new release next to the live one and switches only when the
// new one works. The live release keeps serving throughout.
func (p *Panel) deploy(name string, src source) (err error) {
	mu := p.lockFor(name)
	if !mu.TryLock() {
		return errBusy
	}
	defer mu.Unlock()
	return p.deployLocked(name, src)
}

func (p *Panel) deployLocked(name string, src source) (err error) {
	a, ok := p.st.app(name)
	if !ok {
		return errNoApp
	}
	if a.Kind == "proxy" {
		return bad("a proxy has nothing to deploy")
	}
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Minute)
	defer cancel()
	p.deploying.Store(name, cancel)
	defer p.deploying.Delete(name)

	log, err := os.OpenFile(p.dir.p("logs", name+".deploy.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	step := func(f string, v ...any) {
		fmt.Fprintf(log, "\n%s ▸ %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, v...))
	}
	defer func() {
		if err != nil {
			step("Failed: %v", err)
		} else {
			step("Done")
		}
	}()

	if err := p.makeAppDirs(a); err != nil {
		return err
	}
	now := time.Now()
	rel := Release{ID: strings.Replace(now.UTC().Format("20060102-150405.000"), ".", "-", 1), At: now}
	dir := p.dir.release(name, rel.ID)
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()

	switch {
	case src.zip != "":
		step("Unpacking archive")
		rel.Message = "zip"
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
		if err := unzipFile(src.zip, dir); err != nil {
			return err
		}
	case a.Plugin != "":
		pl, err := p.plugin(a.Plugin)
		if err != nil {
			return err
		}
		step("Plugin %s %s", pl.Name, pl.Version)
		rel.Message = pl.Name + " " + pl.Version
		if err := os.CopyFS(dir, pl.fs); err != nil {
			return err
		}
	case a.Repo != "":
		step("Cloning %s %s", a.Repo, a.Branch)
		if rel.Commit, rel.Message, err = p.gitClone(ctx, a, dir, log); err != nil {
			return err
		}
		fmt.Fprintln(log, rel.Commit, rel.Message)
	default:
		return bad("set a git repository or upload a zip first")
	}

	if err := p.st.updateApp(name, func(s *App) { s.Releases = append(s.Releases, rel) }); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			p.st.updateApp(name, func(s *App) {
				s.Releases = slices.DeleteFunc(s.Releases, func(r Release) bool { return r.ID == rel.ID })
			})
		}
	}()
	a.Releases = append(a.Releases, rel)

	if a.Kind != "compose" {
		if err := chownTree(dir, a.UID); err != nil {
			return err
		}
		if strings.TrimSpace(a.Build) != "" {
			step("Building: %s", a.Build)
			c := exec.CommandContext(ctx, shellName, shellFlag, a.Build)
			c.Dir, c.Stdout, c.Stderr = dir, log, log
			c.Env = p.appEnv(a, rel.ID, 0)
			c.WaitDelay = 5 * time.Second
			prepCmd(c, a.UID)
			err := c.Run()
			killTree(c, true)
			if err != nil {
				return fmt.Errorf("build: %w", err)
			}
		}
	}
	step("Switching to release %s", rel.ID)
	if err := p.activate(ctx, a, rel.ID, log); err != nil {
		return err
	}
	p.pruneReleases(name)
	return nil
}

// activate makes a release live. Caller holds the app lock.
func (p *Panel) activate(ctx context.Context, a *App, release string, log io.Writer) error {
	if _, err := os.Stat(p.dir.release(a.Name, release)); err != nil {
		return bad("release %s is no longer on disk", release)
	}
	port := a.Port
	var fresh, old *proc
	switch a.Kind {
	case "process", "worker":
		if a.Kind == "worker" {
			port = 0
		} else if port == 0 {
			var err error
			if port, err = p.pickPort(); err != nil {
				return err
			}
		}
		// A fixed port, or a worker, cannot have two copies at once.
		exclusive := a.Port != 0 || a.Kind == "worker"
		old = p.getProc(a.Name)
		if exclusive && old != nil {
			old.stop() // stopping again below is harmless
		}
		fresh = p.spawn(a, release, port)
		if err := fresh.waitReady(ctx, time.Minute); err != nil {
			fresh.stop()
			if exclusive && old != nil && a.Current != "" {
				fmt.Fprintln(log, "Restarting the previous release")
				p.setProc(a.Name, p.spawn(old.app, a.Current, old.port))
			}
			return err
		}
	case "compose":
		if port == 0 {
			port = a.CurPort
		}
		if port == 0 {
			var err error
			if port, err = p.pickPort(); err != nil {
				return err
			}
		}
		if err := p.composeUp(ctx, a, release, port, log); err != nil {
			if a.Current != "" && a.Current != release {
				fmt.Fprintln(log, "Going back to the previous release")
				if e := p.composeUp(p.ctx, a, a.Current, port, log); e != nil {
					fmt.Fprintln(log, "That failed too:", e)
				}
			}
			return err
		}
	}
	err := p.st.updateApp(a.Name, func(s *App) { s.Current, s.CurPort, s.Stopped = release, port, false })
	if err != nil {
		if fresh != nil {
			fresh.stop()
		}
		return err
	}
	if fresh != nil {
		p.setProc(a.Name, fresh)
	}
	p.rebuildRoutes()
	if old != nil {
		if old.port != port {
			p.drain(old.port, 10*time.Second)
		}
		old.stop()
	}
	return nil
}

// drain waits for requests already sent to a retired port to finish.
func (p *Panel) drain(port int, limit time.Duration) {
	n := p.inflight(port)
	defer p.active.Delete(port)
	end := time.Now().Add(limit)
	time.Sleep(200 * time.Millisecond) // requests that picked the old route but are not counted yet
	for n.Load() > 0 && time.Now().Before(end) {
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *Panel) inflight(port int) *atomic.Int64 {
	v, _ := p.active.LoadOrStore(port, &atomic.Int64{})
	return v.(*atomic.Int64)
}

func (p *Panel) pruneReleases(name string) {
	a, ok := p.st.app(name)
	if !ok || len(a.Releases) <= keepReleases {
		return
	}
	var keep []Release
	for i, r := range a.Releases {
		if r.ID == a.Current || i >= len(a.Releases)-keepReleases {
			keep = append(keep, r)
		} else if err := os.RemoveAll(p.dir.release(name, r.ID)); err != nil {
			keep = append(keep, r)
		}
	}
	p.st.updateApp(name, func(s *App) { s.Releases = keep })
}

func (p *Panel) start(name string) error {
	a, ok := p.st.app(name)
	if !ok {
		return errNoApp
	}
	if a.Kind == "proxy" || a.Kind == "static" {
		if err := p.st.updateApp(name, func(s *App) { s.Stopped = false }); err != nil {
			return err
		}
		p.rebuildRoutes()
		return nil
	}
	if a.Current == "" {
		return bad("deploy the app first")
	}
	return p.activate(p.ctx, a, a.Current, p.logFor(name))
}

func (p *Panel) stop(name string) error {
	a, ok := p.st.app(name)
	if !ok {
		return errNoApp
	}
	if err := p.halt(a); err != nil {
		return err
	}
	if err := p.st.updateApp(name, func(s *App) { s.Stopped = true }); err != nil {
		return err
	}
	p.rebuildRoutes()
	return nil
}

// halt stops whatever runs without recording it as the wanted state.
func (p *Panel) halt(a *App) error {
	if old := p.setProc(a.Name, nil); old != nil {
		old.stop()
	}
	if a.Kind == "compose" && a.Current != "" {
		return p.compose(p.ctx, a, a.Current, a.CurPort, p.logFor(a.Name), "stop")
	}
	return nil
}

func (p *Panel) remove(name string) error {
	mu := p.lockFor(name)
	if !mu.TryLock() {
		return errBusy
	}
	defer mu.Unlock()
	a, ok := p.st.app(name)
	if !ok {
		return errNoApp
	}
	if err := p.halt(a); err != nil {
		return err
	}
	if a.Kind == "compose" && a.Current != "" {
		if err := p.compose(p.ctx, a, a.Current, a.CurPort, p.logFor(name), "down", "--remove-orphans", "-v"); err != nil {
			return err
		}
	}
	if err := p.st.update(func(s *State) error {
		delete(s.Apps, name)
		for _, u := range s.Users { // a later app of the same name must not inherit access
			u.Apps = slices.DeleteFunc(u.Apps, func(x string) bool { return x == name })
		}
		return nil
	}); err != nil {
		return err
	}
	p.rebuildRoutes()
	if l, ok := p.logs.LoadAndDelete(name); ok {
		l.(*rotLog).close()
	}
	for _, f := range []string{name + ".log", name + ".log.1", name + ".deploy.log"} {
		os.Remove(p.dir.p("logs", f))
	}
	os.Remove(p.dir.p("keys", name))
	os.Remove(p.dir.p("certs", name+".pem"))
	if err := os.RemoveAll(p.dir.app(name)); err != nil {
		return bad("app removed, but some files stayed on disk: %v", err)
	}
	return nil
}

// execInApp runs one command where the app lives: its release folder under its
// own user, or inside its container.
func (p *Panel) execInApp(ctx context.Context, a *App, command string, w io.Writer) error {
	if a.Kind == "proxy" || a.Current == "" {
		return bad("deploy the app first")
	}
	if a.Kind == "compose" {
		svc, err := p.service(ctx, a)
		if err != nil {
			return err
		}
		return p.compose(ctx, a, a.Current, a.CurPort, w, "exec", "-T", svc, "sh", "-c", command)
	}
	c := exec.CommandContext(ctx, shellName, shellFlag, command)
	c.Dir, c.Stdout, c.Stderr = p.dir.release(a.Name, a.Current), w, w
	c.Env = p.appEnv(a, a.Current, 0)
	c.WaitDelay = 5 * time.Second
	prepCmd(c, a.UID)
	defer killTree(c, true)
	return c.Run()
}

// ---- git ----

func (p *Panel) gitClone(ctx context.Context, a *App, dir string, log io.Writer) (commit, msg string, err error) {
	args := []string{"clone", "--template=", "--depth", "1", "--single-branch"}
	if a.Branch != "" {
		args = append(args, "--branch", a.Branch)
	}
	c := exec.CommandContext(ctx, "git", append(args, "--", a.Repo, dir)...)
	c.Env = append(baseEnv(), "HOME="+p.dir.p("tmp"), "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if a.Name != "" {
		if _, err := p.deployKey(a.Name); err != nil {
			return "", "", err
		}
		q := func(s string) string { return `"` + filepath.ToSlash(s) + `"` }
		c.Env = append(c.Env, "GIT_SSH_COMMAND=ssh -F none -i "+q(p.dir.p("keys", a.Name))+
			" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="+q(p.dir.p("keys", "known_hosts")))
	}
	c.Stdout, c.Stderr = log, log
	c.WaitDelay = 5 * time.Second
	prepCmd(c, 0)
	if err := c.Run(); err != nil {
		return "", "", fmt.Errorf("git clone: %w", err)
	}
	g := exec.CommandContext(ctx, "git", "-C", dir, "log", "-1", "--format=%h%n%s")
	g.Env = c.Env
	out, err := g.Output()
	if err != nil {
		return "", "", fmt.Errorf("git log: %w", err)
	}
	commit, msg, _ = strings.Cut(strings.TrimSpace(string(out)), "\n")
	// The history is not needed at run time and must never be served.
	return commit, msg, os.RemoveAll(filepath.Join(dir, ".git"))
}

// deployKey returns the app's public SSH key, creating the pair on first use.
func (p *Panel) deployKey(name string) (string, error) {
	path := p.dir.p("keys", name)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return "", err
		}
		blk, err := ssh.MarshalPrivateKey(priv, "fopanel-"+name)
		if err != nil {
			return "", err
		}
		b = pem.EncodeToMemory(blk)
		if err := writeAtomic(path, b); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	s, err := ssh.ParsePrivateKey(b)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey()))) + " fopanel-" + name, nil
}

// ---- docker compose ----

var composeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}

func (p *Panel) composeCmd(ctx context.Context, a *App, release string, port int, args ...string) (*exec.Cmd, error) {
	dir := p.dir.release(a.Name, release)
	file := ""
	for _, n := range composeNames {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			file = filepath.Join(dir, n)
			break
		}
	}
	if file == "" {
		return nil, bad("no compose.yaml or docker-compose.yml at the top of the project")
	}
	full := append([]string{"compose", "--ansi", "never", "--progress", "plain", "-p", "fopanel-" + a.Name,
		"--project-directory", dir, "-f", file}, args...)
	c := exec.CommandContext(ctx, "docker", full...)
	c.Dir = dir
	env := p.appEnv(a, release, port)
	// The docker client itself needs the panel's own settings, and must not
	// fetch compose fragments from the network.
	home, _ := os.UserHomeDir()
	env = append(env, "HOME="+home, "COMPOSE_EXPERIMENTAL_GIT_REMOTE=false", "COMPOSE_EXPERIMENTAL_OCI_REMOTE=false")
	for _, k := range []string{"DOCKER_HOST", "DOCKER_CONFIG", "DOCKER_CONTEXT", "USERPROFILE"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	c.Env = env
	c.WaitDelay = 5 * time.Second
	prepCmd(c, 0)
	return c, nil
}

func (p *Panel) compose(ctx context.Context, a *App, release string, port int, w io.Writer, args ...string) error {
	c, err := p.composeCmd(ctx, a, release, port, args...)
	if err != nil {
		return err
	}
	c.Stdout, c.Stderr = w, w
	if err := c.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return bad("Docker is not installed on this machine")
		}
		return fmt.Errorf("docker compose %s: %w", args[0], err)
	}
	return nil
}

func (p *Panel) service(ctx context.Context, a *App) (string, error) {
	if a.Service != "" {
		return a.Service, nil
	}
	c, err := p.composeCmd(ctx, a, a.Current, a.CurPort, "config", "--services")
	if err != nil {
		return "", err
	}
	out, err := c.Output()
	if f := strings.Fields(string(out)); err == nil && len(f) > 0 {
		slices.Sort(f)
		return f[0], nil
	}
	return "", bad("could not list the services; set one in the app settings")
}

func (p *Panel) composeUp(ctx context.Context, a *App, release string, port int, log io.Writer) error {
	dir := p.dir.release(a.Name, release)
	// Many projects use env_file: .env, which is not in git by design.
	// Keep the project's own file, if any, and put the panel's values after it.
	if len(a.Env) > 0 {
		env, orig := filepath.Join(dir, ".env"), filepath.Join(dir, ".env.project")
		if _, err := os.Lstat(orig); err != nil {
			b, _ := os.ReadFile(env)
			if err := os.WriteFile(orig, b, 0o600); err != nil {
				return err
			}
		}
		b, err := os.ReadFile(orig)
		if err != nil {
			return err
		}
		if err := writeAtomic(env, append(append(b, '\n'), dotenv(a.Env)...)); err != nil {
			return err
		}
	}
	c, err := p.composeCmd(ctx, a, release, port, "config", "--format", "json", "--no-env-resolution")
	if err != nil {
		return err
	}
	c.Stderr = log
	cfg, err := c.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return bad("Docker is not installed on this machine")
		}
		return fmt.Errorf("docker compose config: %w", err)
	}
	raw := ""
	for _, n := range composeNames {
		b, _ := os.ReadFile(filepath.Join(dir, n))
		raw += string(b)
	}
	issues, err := checkCompose(cfg, raw, dir, p.dir.data(a.Name))
	if err != nil {
		return err
	}
	for _, i := range issues {
		fmt.Fprintln(log, "host access:", i)
	}
	if len(issues) > 0 && !a.AllowHost {
		return bad("this project asks for access to the server: %s. Turn on \"Allow host access\" only if you trust it", strings.Join(issues, "; "))
	}
	return p.compose(ctx, a, release, port, log, "up", "-d", "--build", "--remove-orphans")
}

func dotenv(env map[string]string) []byte {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=\"%s\"\n", k, esc.Replace(env[k]))
	}
	return []byte(b.String())
}

// Everything not listed here needs "Allow host access". An allow list means a
// new compose feature is refused until someone has looked at it.
var (
	okTop = set("name", "services", "networks", "volumes", "secrets", "configs")
	okSvc = set("image", "build", "command", "entrypoint", "environment", "env_file", "depends_on", "networks", "ports",
		"volumes", "restart", "healthcheck", "labels", "working_dir", "user", "init", "read_only", "tmpfs", "stop_signal",
		"stop_grace_period", "expose", "hostname", "container_name", "deploy", "mem_limit", "mem_reservation", "memswap_limit",
		"cpus", "cpu_shares", "pids_limit", "logging", "cap_drop", "ulimits", "shm_size", "profiles", "tty", "stdin_open",
		"extra_hosts", "dns", "scale", "platform", "pull_policy", "secrets", "configs", "links", "network_mode", "attach", "annotations")
	okBuild = set("context", "dockerfile", "dockerfile_inline", "args", "target", "labels", "cache_from", "no_cache", "pull", "tags", "platforms", "shm_size")
)

func set(k ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range k {
		m[s] = true
	}
	return m
}

func checkCompose(cfg []byte, raw, release, data string) ([]string, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(cfg, &top); err != nil {
		return nil, fmt.Errorf("compose config: %w", err)
	}
	var out []string
	add := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	real := func(s string) string { // follow symlinks as far as the path exists
		s = filepath.Clean(s)
		rest := ""
		for cur := s; ; {
			if r, err := filepath.EvalSymlinks(cur); err == nil {
				return filepath.Join(r, rest)
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				return s
			}
			rest = filepath.Join(filepath.Base(cur), rest)
			cur = parent
		}
	}
	release, data = real(release), real(data)
	inside := func(base, path string) bool {
		rel, err := filepath.Rel(base, real(path))
		return err == nil && filepath.IsLocal(rel)
	}
	if strings.Contains(raw, "label_file") {
		add("label_file reads host files")
	}
	for k := range top {
		if !okTop[k] && !strings.HasPrefix(k, "x-") {
			add("unsupported section %q", k)
		}
	}

	type strmap = map[string]json.RawMessage
	section := func(name string) (map[string]strmap, error) {
		m := map[string]strmap{}
		if len(top[name]) == 0 {
			return m, nil
		}
		return m, json.Unmarshal(top[name], &m)
	}
	nets, err := section("networks")
	if err != nil {
		return nil, err
	}
	for n, v := range nets {
		var driver string
		var ext bool
		json.Unmarshal(v["driver"], &driver)
		json.Unmarshal(v["external"], &ext)
		if ext || (driver != "" && driver != "bridge") || len(v["driver_opts"]) > 0 {
			add("network %s is not a private bridge", n)
		}
	}
	vols, err := section("volumes")
	if err != nil {
		return nil, err
	}
	for n, v := range vols {
		var ext bool
		var driver string
		json.Unmarshal(v["external"], &ext)
		json.Unmarshal(v["driver"], &driver)
		if ext || len(v["driver_opts"]) > 0 || (driver != "" && driver != "local") {
			add("volume %s uses an external source or driver options", n)
		}
	}
	for _, sec := range []string{"secrets", "configs"} {
		m, err := section(sec)
		if err != nil {
			return nil, err
		}
		for n, v := range m {
			var file string
			json.Unmarshal(v["file"], &file)
			if file != "" && !inside(release, file) {
				add("%s %s reads %s", sec, n, file)
			}
		}
	}

	svcs, err := section("services")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(svcs))
	for n := range svcs {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		s := svcs[n]
		for k, v := range s {
			empty := slices.Contains([]string{"null", "false", "[]", "{}", `""`}, string(v))
			if !okSvc[k] && !strings.HasPrefix(k, "x-") && !empty {
				add("%s uses %s", n, k)
			}
		}
		var svc struct {
			NetworkMode string `json:"network_mode"`
			Ports       []struct {
				HostIP    string `json:"host_ip"`
				Published any    `json:"published"`
				Target    int    `json:"target"`
			} `json:"ports"`
			Volumes []struct {
				Type, Source, Target string
				ReadOnly             bool `json:"read_only"`
			} `json:"volumes"`
			EnvFile []struct{ Path string } `json:"env_file"`
			Build   map[string]any          `json:"build"`
		}
		b, _ := json.Marshal(s)
		if err := json.Unmarshal(b, &svc); err != nil {
			return nil, fmt.Errorf("compose service %s: %w", n, err)
		}
		if m := svc.NetworkMode; m != "" && m != "bridge" && m != "none" && m != "default" && !strings.HasPrefix(m, "service:") {
			add("%s uses network mode %s", n, m)
		}
		for _, pt := range svc.Ports {
			if pt.HostIP != "127.0.0.1" && pt.HostIP != "::1" {
				add("%s opens port %v to the internet (write 127.0.0.1:%v:%d)", n, pt.Published, pt.Published, pt.Target)
			}
		}
		for _, v := range svc.Volumes {
			switch v.Type {
			case "volume", "tmpfs":
			case "bind":
				if inside(data, v.Source) || (v.ReadOnly && inside(release, v.Source)) {
					continue
				}
				if inside(release, v.Source) {
					add("%s writes to %s, which is replaced on every deploy (use ${DATA_DIR} instead)", n, v.Target)
				} else {
					add("%s mounts %s", n, v.Source)
				}
			default:
				add("%s uses a %s mount", n, v.Type)
			}
		}
		for _, e := range svc.EnvFile {
			if !inside(release, e.Path) {
				add("%s reads %s", n, e.Path)
			}
		}
		for k, v := range svc.Build {
			if !okBuild[k] {
				add("%s build uses %s", n, k)
			}
			if k == "context" {
				if c, _ := v.(string); !inside(release, c) {
					add("%s builds from %s", n, c)
				}
			}
		}
		if ctx, _ := svc.Build["context"].(string); ctx != "" {
			if df, _ := svc.Build["dockerfile"].(string); df != "" {
				if !filepath.IsAbs(df) {
					df = filepath.Join(ctx, df)
				}
				if !inside(release, df) {
					add("%s builds from %s", n, df)
				}
			}
		}
	}
	return out, nil
}

// containerStates maps app name to "2/2 running"; cached because the UI polls.
func (p *Panel) containerStates() map[string][2]int {
	p.ctrMu.Lock()
	defer p.ctrMu.Unlock()
	if time.Since(p.ctrAt) < 3*time.Second {
		return p.ctr
	}
	p.ctrAt, p.ctr = time.Now(), map[string][2]int{}
	ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "ps", "-a", "--filter", "label=com.docker.compose.project",
		"--format", `{{.Label "com.docker.compose.project"}} {{.State}}`).Output()
	if err != nil {
		return p.ctr
	}
	for _, l := range strings.Split(string(out), "\n") {
		proj, state, _ := strings.Cut(strings.TrimSpace(l), " ")
		if name, ok := strings.CutPrefix(proj, "fopanel-"); ok {
			c := p.ctr[name]
			c[1]++
			if state == "running" {
				c[0]++
			}
			p.ctr[name] = c
		}
	}
	return p.ctr
}
