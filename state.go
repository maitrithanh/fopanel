package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type Release struct {
	ID      string    `json:"id"`
	Commit  string    `json:"commit"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

type Cron struct {
	Spec    string `json:"spec"`
	Command string `json:"command"`
}

// AppConfig is what the admin edits. App adds what the panel maintains.
type AppConfig struct {
	Kind       string            `json:"kind"` // static | process | worker | compose | proxy
	Domains    []string          `json:"domains"`
	TLS        string            `json:"tls"` // auto | custom | off
	Repo       string            `json:"repo"`
	Branch     string            `json:"branch"`
	Build      string            `json:"build"`
	Start      string            `json:"start"`
	Public     string            `json:"public"`  // static: sub directory to serve
	SPA        bool              `json:"spa"`     // static: unknown paths serve index.html
	Port       int               `json:"port"`    // 0 = panel picks one
	Target     string            `json:"target"`  // proxy: upstream URL
	Service    string            `json:"service"` // compose: service used by console and cron
	Env        map[string]string `json:"env"`
	AllowHost  bool              `json:"allowHost"` // compose: skip the host-access policy
	Crons      []Cron            `json:"crons"`
	BackupCron string            `json:"backupCron"`
}

type App struct {
	Name string `json:"name"`
	AppConfig
	HookSecret string    `json:"hookSecret"`
	UID        int       `json:"uid"`
	Stopped    bool      `json:"stopped"`
	Current    string    `json:"current"`
	CurPort    int       `json:"curPort"`
	Releases   []Release `json:"releases"`
	Plugin     string    `json:"plugin"`
}

type Settings struct {
	PanelDomain string   `json:"panelDomain"`
	AllowIPs    []string `json:"allowIPs"`
}

type State struct {
	Users    map[string]*User `json:"users"`
	NextUID  int              `json:"nextUID"`
	Settings Settings         `json:"settings"`
	Apps     map[string]*App  `json:"apps"`

	// From before there were accounts; openStore turns them into the user "admin".
	OldHash string `json:"passwordHash,omitempty"`
	OldTOTP string `json:"totpSecret,omitempty"`
}

// Store keeps the whole state in one JSON file.
// ponytail: one lock and a full rewrite per change; move to SQLite past a few thousand apps.
type Store struct {
	mu   sync.RWMutex
	path string
	s    State
}

func openStore(path string) (*Store, error) {
	st := &Store{path: path, s: State{NextUID: 50001, Apps: map[string]*App{}, Users: map[string]*User{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &st.s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if st.s.Apps == nil {
		st.s.Apps = map[string]*App{}
	}
	if st.s.Users == nil {
		st.s.Users = map[string]*User{}
	}
	if len(st.s.Users) == 0 && st.s.OldHash != "" {
		st.s.Users["admin"] = &User{Name: "admin", Hash: st.s.OldHash, TOTPSecret: st.s.OldTOTP, Role: "admin", AllApps: true}
	}
	st.s.OldHash, st.s.OldTOTP = "", ""
	return st, nil
}

func clone[T any](v T) T {
	b, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(b, &out)
	return out
}

func (st *Store) view() State {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return clone(st.s)
}

func (st *Store) app(name string) (*App, bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	a, ok := st.s.Apps[name]
	if !ok {
		return nil, false
	}
	return clone(a), true
}

// update applies fn to a copy, persists it, then swaps it in, so a failed
// write never leaves memory and disk disagreeing.
func (st *Store) update(fn func(*State) error) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := clone(st.s)
	if next.Apps == nil {
		next.Apps = map[string]*App{}
	}
	if err := fn(&next); err != nil {
		return err
	}
	b, err := json.MarshalIndent(next, "", " ")
	if err != nil {
		return err
	}
	if err := writeAtomic(st.path, b); err != nil {
		return err
	}
	st.s = next
	return nil
}

func (st *Store) updateApp(name string, fn func(*App)) error {
	return st.update(func(s *State) error {
		a, ok := s.Apps[name]
		if !ok {
			return errNoApp
		}
		fn(a)
		return nil
	})
}

func writeAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ---- validation ----

type userError string

func (e userError) Error() string { return string(e) }

func bad(f string, a ...any) error { return userError(fmt.Sprintf(f, a...)) }

var (
	errNoApp  = userError("app not found")
	errBusy   = userError("another operation is running for this app, try again shortly")
	reName    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}[a-z0-9]$`)
	reDomain  = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	reEnv     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	reBranch  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,200}$`)
	reService = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	reSCP     = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9][A-Za-z0-9.-]*:[A-Za-z0-9._~/-]+$`)
	// Windows refuses these as file names.
	reReserved = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)
)

func validRepo(r string) error {
	if reSCP.MatchString(r) {
		return nil
	}
	u, err := url.Parse(r)
	if err != nil || u.Host == "" || strings.HasPrefix(u.Host, "-") || (u.Scheme != "https" && u.Scheme != "ssh") {
		return bad("repository must be an https:// or git@host:owner/repo address")
	}
	if u.Scheme == "ssh" && u.User != nil && strings.HasPrefix(u.User.Username(), "-") {
		return bad("invalid repository user")
	}
	return nil
}

func validDomain(d string) bool {
	return len(d) <= 253 && reDomain.MatchString(d) && net.ParseIP(d) == nil
}

func (c *AppConfig) validate() error {
	if !slices.Contains([]string{"static", "process", "worker", "compose", "proxy"}, c.Kind) {
		return bad("unknown app type %q", c.Kind)
	}
	if c.TLS == "" {
		c.TLS = "auto"
	}
	if !slices.Contains([]string{"auto", "custom", "off"}, c.TLS) {
		return bad("unknown HTTPS mode %q", c.TLS)
	}
	ds := []string{}
	for _, d := range c.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if !validDomain(d) {
			return bad("invalid domain %q", d)
		}
		if !slices.Contains(ds, d) {
			ds = append(ds, d)
		}
	}
	c.Domains = ds
	c.Repo, c.Branch = strings.TrimSpace(c.Repo), strings.TrimSpace(c.Branch)
	if c.Repo != "" {
		if err := validRepo(c.Repo); err != nil {
			return err
		}
	}
	if c.Branch != "" && !reBranch.MatchString(c.Branch) {
		return bad("invalid branch name")
	}
	if c.Kind == "process" || c.Kind == "worker" {
		if strings.TrimSpace(c.Start) == "" {
			return bad("start command is required")
		}
	}
	if c.Public != "" && !filepath.IsLocal(filepath.FromSlash(c.Public)) {
		return bad("public folder must be inside the app")
	}
	if c.Service != "" && !reService.MatchString(c.Service) {
		return bad("invalid service name")
	}
	if c.Port != 0 && (c.Port < 1024 || c.Port > 65535) {
		return bad("port must be between 1024 and 65535")
	}
	if c.Kind == "proxy" {
		u, err := url.Parse(c.Target)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return bad("target must look like http://127.0.0.1:3000")
		}
	}
	for k, v := range c.Env {
		if !reEnv.MatchString(k) {
			return bad("invalid variable name %q", k)
		}
		if strings.ContainsRune(v, 0) {
			return bad("variable %s contains a NUL byte", k)
		}
	}
	for _, cr := range c.Crons {
		if _, err := parseCron(cr.Spec); err != nil {
			return err
		}
		if strings.TrimSpace(cr.Command) == "" {
			return bad("scheduled job needs a command")
		}
	}
	if c.BackupCron != "" {
		if _, err := parseCron(c.BackupCron); err != nil {
			return err
		}
	}
	return nil
}

func checkDomainsFree(s *State, app string, domains []string) error {
	for _, d := range domains {
		if d == s.Settings.PanelDomain {
			return bad("%s is used by the panel", d)
		}
		for n, o := range s.Apps {
			if n != app && slices.Contains(o.Domains, d) {
				return bad("%s is already used by %s", d, n)
			}
		}
	}
	return nil
}

// ---- directories ----

// Layout: <data>/apps/<name>/{releases/<id>,data,home}; everything the panel
// itself needs sits outside apps/ and is readable by the panel user only.
type dirs struct{ root string }

func (d dirs) p(parts ...string) string { return filepath.Join(append([]string{d.root}, parts...)...) }

func (d dirs) app(n string) string         { return d.p("apps", n) }
func (d dirs) release(n, id string) string { return d.p("apps", n, "releases", id) }
func (d dirs) data(n string) string        { return d.p("apps", n, "data") }
func (d dirs) home(n string) string        { return d.p("apps", n, "home") }

func (d dirs) init() error {
	if err := os.MkdirAll(d.root, 0o711); err != nil {
		return err
	}
	for _, s := range []string{"logs", "keys", "certs", "backups", "plugins", "acme", "tmp"} {
		if err := os.MkdirAll(d.p(s), 0o700); err != nil {
			return err
		}
	}
	return os.MkdirAll(d.p("apps"), 0o711)
}

func defaultDataDir() string {
	if os.Geteuid() == 0 {
		return "/var/lib/fopanel"
	}
	if runtime.GOOS == "windows" {
		if p := os.Getenv("ProgramData"); p != "" {
			return filepath.Join(p, "fopanel")
		}
	}
	c, err := os.UserConfigDir()
	if err != nil {
		return "fopanel-data"
	}
	return filepath.Join(c, "fopanel")
}
