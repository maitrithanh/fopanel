package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"rsc.io/qr"
)

// Built from ui/ with "npm run build"; committed so that "go build" needs no Node.
//
//go:embed all:web
var webFiles embed.FS

const maxUpload = 2 << 30

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

func (p *Panel) buildPanelHandler() http.Handler {
	api := http.NewServeMux()
	// Rights are checked here and nowhere else: a route cannot be added without naming its need.
	on := func(need perm, pattern string, h handler) {
		api.Handle(pattern, wrap(func(w http.ResponseWriter, r *http.Request) (any, error) {
			if err := userOf(r).allow(need, r.PathValue("app")); err != nil {
				return nil, err
			}
			return h(w, r)
		}))
	}

	on(permFirst, "POST /api/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p.auth.logout(r)
		setCookie(w, "", -1)
		return nil, nil
	})
	on(permSelf, "GET /api/overview", p.apiOverview)
	on(permAdmin, "POST /api/apps", p.apiCreate)
	on(permView, "GET /api/apps/{app}", p.apiApp)
	on(permAdmin, "PUT /api/apps/{app}", p.apiSave)
	on(permAdmin, "DELETE /api/apps/{app}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p.note(r, "delete")
		return nil, p.remove(r.PathValue("app"))
	})
	on(permDeploy, "POST /api/apps/{app}/deploy", p.apiDeploy)
	on(permDeploy, "POST /api/apps/{app}/cancel", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if c, ok := p.deploying.Load(r.PathValue("app")); ok {
			c.(context.CancelFunc)()
		}
		return nil, nil
	})
	for op, need := range map[string]perm{"start": permDeploy, "stop": permDeploy, "restart": permDeploy, "rollback": permDeploy,
		"backup": permAdmin, "restore": permAdmin} {
		on(need, "POST /api/apps/{app}/"+op, func(w http.ResponseWriter, r *http.Request) (any, error) { return p.apiOp(r, op) })
	}
	on(permFirst, "GET /api/me", func(w http.ResponseWriter, r *http.Request) (any, error) { return viewUser(userOf(r)), nil })
	on(permAdmin, "GET /api/users", p.apiUsers)
	on(permAdmin, "POST /api/users", p.apiUserAdd)
	on(permAdmin, "PUT /api/users/{user}", p.apiUserSave)
	on(permAdmin, "DELETE /api/users/{user}", p.apiUserDel)
	on(permAdmin, "POST /api/users/{user}/reset", p.apiUserReset)
	on(permView, "GET /api/apps/{app}/log", p.apiLog)
	on(permAdmin, "POST /api/apps/{app}/exec", p.apiExec)
	on(permAdmin, "POST /api/apps/{app}/action", p.apiAction)
	on(permAdmin, "PUT /api/apps/{app}/cert", p.apiCert)
	on(permAdmin, "GET /api/apps/{app}/files", p.apiFiles)
	on(permAdmin, "GET /api/apps/{app}/file", p.apiFileGet)
	on(permAdmin, "PUT /api/apps/{app}/file", p.apiFilePut)
	on(permAdmin, "POST /api/apps/{app}/files", p.apiFileOp)
	on(permAdmin, "GET /api/apps/{app}/backups", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return p.backups(r.PathValue("app")), nil
	})
	on(permAdmin, "GET /api/apps/{app}/backups/{file}", p.apiBackupGet)
	on(permSelf, "GET /api/metrics", func(w http.ResponseWriter, r *http.Request) (any, error) { return p.history(), nil })
	on(permSelf, "GET /api/plugins", func(w http.ResponseWriter, r *http.Request) (any, error) {
		type view struct {
			*Plugin
			Compose string `json:"compose"`
		}
		out := []view{}
		for _, pl := range p.plugins() {
			b, _ := fs.ReadFile(pl.fs, "compose.yaml")
			out = append(out, view{pl, string(b)})
		}
		return out, nil
	})
	on(permAdmin, "POST /api/plugins", p.apiPluginAdd)
	on(permAdmin, "DELETE /api/plugins/{id}", p.apiPluginDel)
	on(permAdmin, "GET /api/settings", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s := p.st.view()
		return map[string]any{"settings": s.Settings, "yourIP": clientIP(r)}, nil
	})
	on(permAdmin, "PUT /api/settings", p.apiSettings)
	on(permFirst, "POST /api/password", p.apiPassword)
	on(permSelf, "POST /api/totp", p.apiTOTP)
	on(permAdmin, "GET /api/audit", func(w http.ResponseWriter, r *http.Request) (any, error) { return p.auditTail(200), nil })

	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := p.auth.user(r)
		if u == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "login required"})
			return
		}
		api.ServeHTTP(w, withUser(r, u))
	})

	web, _ := fs.Sub(webFiles, "web")
	mux := http.NewServeMux()
	mux.Handle("POST /api/login", wrap(p.apiLogin))
	mux.Handle("/api/", guarded)
	mux.Handle("/", serveUI(web, p.logoSources))
	safe := http.NewCrossOriginProtection().Handler(mux) // rejects cross-site writes (CSRF)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/hook/"); ok { // authenticated by its signature
			p.hook(w, r, name)
			return
		}
		p.st.mu.RLock()
		allow := p.st.s.Settings.AllowIPs
		p.st.mu.RUnlock()
		if !ipAllowed(allow, clientIP(r)) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		safe.ServeHTTP(w, r)
	})
}

// serveUI sends the built interface. Radix adds two small <style> elements at
// run time; a nonce, new for every page load, lets those through and no others.
func serveUI(web fs.FS, logos func() string) http.Handler {
	files := http.FileServerFS(web)
	page, _ := fs.ReadFile(web, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if r.URL.Path == "/" {
			nonce := randToken(16)
			h.Set("Content-Security-Policy", strings.NewReplacer("style-src 'self'", "style-src 'self' 'nonce-"+nonce+"'",
				"img-src 'self' data:", "img-src 'self' data:"+logos()).Replace(h.Get("Content-Security-Policy")))
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write(bytes.Replace(page, []byte("__NONCE__"), []byte(nonce), 1))
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/assets/") {
			files.ServeHTTP(w, r)
			return
		}
		b, err := fs.ReadFile(web, strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Cache-Control", "public, max-age=31536000, immutable") // the name carries a content hash
		h.Set("Content-Type", mimeOf(r.URL.Path))
		if strings.HasSuffix(r.URL.Path, ".woff2") || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Write(b)
			return
		}
		h.Set("Content-Encoding", "gzip")
		h.Set("Vary", "Accept-Encoding")
		gz := gzip.NewWriter(w)
		gz.Write(b)
		gz.Close()
	})
}

// mimeOf is fixed on purpose: Windows takes its MIME table from the registry,
// where a wrong entry for .js would stop the page from loading.
func mimeOf(name string) string {
	switch path.Ext(name) {
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".woff2":
		return "font/woff2"
	case ".png":
		return "image/png"
	case ".svg":
		return "image/svg+xml"
	}
	return "application/octet-stream"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

var errHandled = errors.New("response already written")

func wrap(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := h(w, r)
		switch {
		case errors.Is(err, errHandled):
		case err != nil:
			code := http.StatusInternalServerError
			if err == errNotYou || err == errRenewPw {
				code = http.StatusForbidden
			} else if _, ok := errors.AsType[userError](err); ok {
				code = http.StatusBadRequest
			}
			writeJSON(w, code, map[string]string{"error": err.Error()})
		case v == nil:
			writeJSON(w, 200, map[string]bool{"ok": true})
		default:
			writeJSON(w, 200, v)
		}
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return bad("bad request: %v", err)
	}
	return nil
}

func (p *Panel) note(r *http.Request, action string) {
	p.log(r, action, r.PathValue("app"))
}

// ---- session ----

func (p *Panel) apiLogin(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Name, Password, Code string }
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	tok, err := p.auth.login(clientIP(r), name, in.Password, strings.TrimSpace(in.Code))
	if err != nil {
		if err.Error() != "code required" {
			who := "unknown account" // what was typed may be a password in the wrong box
			if p.st.user(name) != nil {
				who = name
			}
			p.audit(clientIP(r), "login failed", who+": "+err.Error())
		}
		return nil, err
	}
	p.auditAs(name, clientIP(r), "login", "")
	setCookie(w, tok, int(sessionMax.Seconds()))
	return nil, nil
}

// updateMe changes the signed-in user's own account.
func (p *Panel) updateMe(r *http.Request, fn func(*User)) error {
	return p.st.update(func(s *State) error {
		u := s.Users[userOf(r).Name]
		if u == nil || u.Hash != userOf(r).Hash { // removed or reset a moment ago
			return errNoUser
		}
		fn(u)
		return nil
	})
}

func (p *Panel) apiPassword(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Current, Next string }
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	if err := p.auth.confirm(r, in.Current); err != nil {
		return nil, err
	}
	if in.Next == in.Current {
		return nil, bad("choose a password different from the current one")
	}
	h, err := hashPassword(in.Next)
	if err != nil {
		return nil, err
	}
	// The new hash ends every session of this user, including a possible intruder's.
	if err := p.updateMe(r, func(u *User) { u.Hash, u.MustChange = h, false }); err != nil {
		return nil, err
	}
	p.note(r, "password changed")
	return nil, nil
}

// apiTOTP: no code = propose a secret; secret+code = turn on; password with off = turn off.
func (p *Panel) apiTOTP(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Secret, Code, Password string
		Off                    bool
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	me := userOf(r)
	if in.Off {
		if err := p.auth.confirm(r, in.Password); err != nil {
			return nil, err
		}
		p.note(r, "2FA off")
		return nil, p.updateMe(r, func(u *User) { u.TOTPSecret = "" })
	}
	if me.TOTPSecret != "" {
		return nil, bad("two-step login is already on")
	}
	if in.Code == "" {
		sec := newTOTPSecret()
		u := "otpauth://totp/fopanel:" + me.Name + "?" + url.Values{"secret": {sec}, "issuer": {"fopanel"}}.Encode()
		code, err := qr.Encode(u, qr.M)
		if err != nil {
			return nil, err
		}
		return map[string]string{"secret": sec, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())}, nil
	}
	if len(in.Secret) != 32 || !p.auth.checkTOTP(in.Secret, strings.TrimSpace(in.Code)) {
		return nil, bad("that code does not match, check the clock on your phone and server")
	}
	p.note(r, "2FA on")
	return nil, p.updateMe(r, func(u *User) { u.TOTPSecret = in.Secret })
}

func (p *Panel) apiSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	var in Settings
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	in.PanelDomain = strings.ToLower(strings.TrimSpace(in.PanelDomain))
	if in.PanelDomain != "" && !validDomain(in.PanelDomain) {
		return nil, bad("invalid domain %q", in.PanelDomain)
	}
	ips := []string{}
	for _, s := range in.AllowIPs {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if _, err := parsePrefix(s); err != nil {
			return nil, bad("%q is not an IP address or range", s)
		}
		ips = append(ips, s)
	}
	in.AllowIPs = ips
	if !ipAllowed(ips, clientIP(r)) {
		return nil, bad("this list would lock you out, add your address %s", clientIP(r))
	}
	err := p.st.update(func(s *State) error {
		for n, a := range s.Apps {
			if slices.Contains(a.Domains, in.PanelDomain) {
				return bad("%s is already used by %s", in.PanelDomain, n)
			}
		}
		s.Settings = in
		return nil
	})
	if err == nil && in.PanelDomain != "" {
		p.warmCert([]string{in.PanelDomain})
	}
	p.note(r, "settings")
	return nil, err
}

// ---- apps ----

type appView struct {
	*App
	Status    string     `json:"status"` // running | stopped | down | idle
	Restarts  int        `json:"restarts"`
	Since     *time.Time `json:"since"`
	Deploying bool       `json:"deploying"`
	Certs     []certInfo `json:"certs"`
}

func (p *Panel) viewApp(a *App, ctr map[string][2]int) appView {
	v := appView{App: a, Status: "idle", Certs: p.certs(a)}
	_, v.Deploying = p.deploying.Load(a.Name)
	switch {
	case a.Stopped:
		v.Status = "stopped"
	case a.Kind == "proxy":
		v.Status = "running"
	case a.Current == "":
	case a.Kind == "static":
		v.Status = "running"
	case a.Kind == "compose":
		v.Status = "down"
		if c := ctr[a.Name]; c[0] > 0 {
			v.Status = "running"
		}
	default:
		v.Status = "down"
		if pr := p.getProc(a.Name); pr != nil {
			pr.mu.Lock()
			if v.Restarts = pr.restarts; pr.running {
				v.Status = "running"
				t := pr.started
				v.Since = &t
			}
			pr.mu.Unlock()
		}
	}
	return v
}

func (p *Panel) apiOverview(w http.ResponseWriter, r *http.Request) (any, error) {
	apps, ctr := []appView{}, map[string][2]int(nil)
	s, me := p.st.view(), userOf(r)
	for _, a := range s.Apps {
		if !me.sees(a.Name) {
			continue
		}
		if a.Kind == "compose" && ctr == nil {
			ctr = p.containerStates()
		}
		v := p.viewApp(a, ctr)
		v.App = a.forUser(me)
		v.App.Env, v.App.HookSecret = nil, "" // the list does not need secrets
		apps = append(apps, v)
	}
	slices.SortFunc(apps, func(a, b appView) int { return strings.Compare(a.Name, b.Name) })
	stats := map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH}
	stats["hostname"], _ = os.Hostname()
	stats["cores"] = runtime.NumCPU()
	if h := p.history(); len(h) > 0 {
		stats["cpu"] = h[len(h)-1].CPU
	}
	if m, err := mem.VirtualMemory(); err == nil {
		stats["memUsed"], stats["memTotal"] = m.Total-m.Available, m.Total
	}
	if d, err := disk.Usage(p.dir.root); err == nil {
		stats["diskUsed"], stats["diskTotal"] = d.Used, d.Used+d.Free
	}
	if u, err := host.Uptime(); err == nil {
		stats["uptime"] = u
	}
	_, dockerErr := exec.LookPath("docker")
	_, gitErr := exec.LookPath("git")
	warnings := []string{}
	if me.Role == "admin" {
		warnings = p.warnings()
	}
	return map[string]any{"apps": apps, "host": stats, "version": version, "warnings": warnings, "me": viewUser(me),
		"docker": dockerErr == nil, "git": gitErr == nil, "isolated": canIsolate()}, nil
}

func (p *Panel) apiApp(w http.ResponseWriter, r *http.Request) (any, error) {
	a, ok := p.st.app(r.PathValue("app"))
	if !ok {
		return nil, errNoApp
	}
	var ctr map[string][2]int
	if a.Kind == "compose" {
		ctr = p.containerStates()
	}
	v, admin := p.viewApp(a, ctr), userOf(r).Role == "admin"
	v.App = a.forUser(userOf(r))
	out := map[string]any{"app": v, "canZip": p.zipAllowed(userOf(r), a) == nil}
	if admin {
		out["dataDir"] = p.dir.data(a.Name)
	}
	if admin && a.Kind != "proxy" && a.Plugin == "" {
		if k, err := p.deployKey(a.Name); err == nil {
			out["deployKey"] = k
		}
	}
	if a.Plugin != "" {
		if pl, err := p.plugin(a.Plugin); err == nil {
			out["plugin"] = pl
		}
	}
	return out, nil
}

func (p *Panel) apiCreate(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name   string            `json:"name"`
		Plugin string            `json:"plugin"`
		Params map[string]string `json:"params"`
		Config AppConfig         `json:"config"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	if !reName.MatchString(in.Name) || reReserved.MatchString(in.Name) {
		return nil, bad("name: 2 to 32 characters, a-z 0-9 and -, starting with a letter")
	}
	if in.Plugin != "" {
		pl, err := p.plugin(in.Plugin)
		if err != nil {
			return nil, err
		}
		if in.Config.Env, err = fillParams(pl.Params, in.Params); err != nil {
			return nil, err
		}
		in.Config.Kind, in.Config.Service, in.Config.Repo = "compose", pl.Service, ""
	}
	if err := in.Config.validate(); err != nil {
		return nil, err
	}
	err := p.st.update(func(s *State) error {
		if s.Apps[in.Name] != nil {
			return bad("%s already exists", in.Name)
		}
		if err := checkDomainsFree(s, in.Name, in.Config.Domains); err != nil {
			return err
		}
		s.Apps[in.Name] = &App{Name: in.Name, AppConfig: in.Config, Plugin: in.Plugin, UID: s.NextUID, HookSecret: randToken(24)}
		s.NextUID++
		return nil
	})
	if err != nil {
		return nil, err
	}
	p.log(r, "create", in.Name)
	p.rebuildRoutes()
	if in.Config.TLS == "auto" {
		p.warmCert(in.Config.Domains)
	}
	if in.Plugin != "" || in.Config.Repo != "" {
		p.queueDeploy(in.Name)
	}
	return nil, nil
}

func (p *Panel) apiSave(w http.ResponseWriter, r *http.Request) (any, error) {
	name := r.PathValue("app")
	var in AppConfig
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	err := p.st.update(func(s *State) error {
		a := s.Apps[name]
		if a == nil {
			return errNoApp
		}
		if a.Kind != in.Kind {
			return bad("the app type cannot change, create a new app instead")
		}
		if err := checkDomainsFree(s, name, in.Domains); err != nil {
			return err
		}
		a.AppConfig = in
		return nil
	})
	if err != nil {
		return nil, err
	}
	p.note(r, "settings saved")
	p.rebuildRoutes()
	if in.TLS == "auto" {
		p.warmCert(in.Domains)
	}
	return nil, nil
}

func (p *Panel) upload(w http.ResponseWriter, r *http.Request) (string, error) {
	f, err := os.CreateTemp(p.dir.p("tmp"), "upload-")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxUpload))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return "", bad("upload failed: %v", err)
	}
	return f.Name(), nil
}

// zipAllowed: a zip is code of the sender's choice. Where nothing keeps that code
// away from the panel's own files, sending it equals being an administrator.
func (p *Panel) zipAllowed(u *User, a *App) error {
	if u.Role == "admin" || (a.Plugin == "" && !a.AllowHost && (a.Kind == "compose" || canIsolate())) {
		return nil
	}
	return bad("only an administrator can upload a zip here, because this app is not isolated from the server")
}

func (p *Panel) apiDeploy(w http.ResponseWriter, r *http.Request) (any, error) {
	name := r.PathValue("app")
	a, ok := p.st.app(name)
	if !ok {
		return nil, errNoApp
	}
	if r.Header.Get("Content-Type") != "application/zip" {
		p.note(r, "deploy")
		p.queueDeploy(name)
		return nil, nil
	}
	if err := p.zipAllowed(userOf(r), a); err != nil {
		return nil, err
	}
	file, err := p.upload(w, r)
	if err != nil {
		return nil, err
	}
	p.note(r, "deploy zip")
	go func() {
		defer os.Remove(file)
		if err := p.deploy(name, source{zip: file}); err != nil {
			p.audit("panel", "deploy failed", name+": "+err.Error())
		}
	}()
	return nil, nil
}

func (p *Panel) apiOp(r *http.Request, op string) (any, error) {
	name := r.PathValue("app")
	arg := r.URL.Query().Get("id")
	p.note(r, strings.TrimSpace(op+" "+arg))
	switch op { // these take the app lock themselves
	case "backup":
		f, err := p.backup(name)
		return map[string]string{"file": f}, err
	case "restore":
		return nil, p.restore(name, arg)
	}
	mu := p.lockFor(name)
	if !mu.TryLock() {
		return nil, errBusy
	}
	defer mu.Unlock()
	switch op {
	case "start", "restart":
		return nil, p.start(name)
	case "stop":
		return nil, p.stop(name)
	case "rollback":
		a, ok := p.st.app(name)
		if !ok {
			return nil, errNoApp
		}
		if !slices.ContainsFunc(a.Releases, func(x Release) bool { return x.ID == arg }) {
			return nil, bad("unknown release")
		}
		return nil, p.activate(p.ctx, a, arg, p.logFor(name))
	}
	return nil, bad("unknown operation")
}

func (p *Panel) apiLog(w http.ResponseWriter, r *http.Request) (any, error) {
	name, q := r.PathValue("app"), r.URL.Query()
	a, ok := p.st.app(name)
	if !ok {
		return nil, errNoApp
	}
	if q.Get("which") == "containers" {
		if a.Kind != "compose" || a.Current == "" {
			return map[string]any{"text": "", "offset": 0}, nil
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		var b strings.Builder
		err := p.compose(ctx, a, a.Current, a.CurPort, &b, "logs", "--no-color", "--tail", "300")
		return map[string]any{"text": b.String(), "offset": 0}, err
	}
	file := name + ".log"
	if q.Get("which") == "deploy" {
		file = name + ".deploy.log"
	}
	off, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil {
		off = -1
	}
	b, next, err := tailFile(p.dir.p("logs", file), off, 128<<10)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{"text": "", "offset": 0}, nil
	}
	return map[string]any{"text": string(b), "offset": next}, err
}

type flushWriter struct{ w http.ResponseWriter }

func (f flushWriter) Write(b []byte) (int, error) {
	n, err := f.w.Write(b)
	http.NewResponseController(f.w).Flush()
	return n, err
}

// stream sends command output as it appears; closing the page stops the command.
func stream(w http.ResponseWriter, run func(io.Writer) error) (any, error) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	out := flushWriter{w}
	if err := run(out); err != nil {
		fmt.Fprintf(out, "\n✗ %v\n", err)
	} else {
		fmt.Fprint(out, "\n✓\n")
	}
	return nil, errHandled
}

func (p *Panel) apiExec(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Command string }
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	a, ok := p.st.app(r.PathValue("app"))
	if !ok {
		return nil, errNoApp
	}
	p.log(r, "command", a.Name+": "+in.Command)
	return stream(w, func(out io.Writer) error { return p.execInApp(r.Context(), a, in.Command, out) })
}

func (p *Panel) apiAction(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		ID     string
		Params map[string]string
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	a, ok := p.st.app(r.PathValue("app"))
	if !ok || a.Plugin == "" || a.Current == "" {
		return nil, errNoApp
	}
	p.log(r, "plugin action", a.Name+": "+in.ID)
	return stream(w, func(out io.Writer) error { return p.runAction(r.Context(), a, in.ID, in.Params, out) })
}

func (p *Panel) apiCert(w http.ResponseWriter, r *http.Request) (any, error) {
	name := r.PathValue("app")
	var in struct{ Cert, Key string }
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	if _, ok := p.st.app(name); !ok {
		return nil, errNoApp
	}
	b := []byte(strings.TrimSpace(in.Cert) + "\n" + strings.TrimSpace(in.Key) + "\n")
	c, err := tls.X509KeyPair(b, b)
	if err != nil {
		return nil, bad("certificate and key do not work together: %v", err)
	}
	if time.Now().After(c.Leaf.NotAfter) {
		return nil, bad("this certificate has expired")
	}
	if err := writeAtomic(p.dir.p("certs", name+".pem"), b); err != nil {
		return nil, err
	}
	if err := p.st.updateApp(name, func(a *App) { a.TLS = "custom" }); err != nil {
		return nil, err
	}
	p.note(r, "certificate")
	p.rebuildRoutes()
	return nil, nil
}

// ---- files ----

func (p *Panel) apiFiles(w http.ResponseWriter, r *http.Request) (any, error) {
	root, _, err := p.appRoot(r.PathValue("app"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := cleanPath(r.URL.Query().Get("path"))
	if err != nil {
		return nil, err
	}
	l, err := listDir(root, dir)
	return l, fileErr(err)
}

func fileErr(err error) error {
	if _, ok := errors.AsType[*fs.PathError](err); ok {
		return bad("%v", err)
	}
	return err
}

func (p *Panel) apiFileGet(w http.ResponseWriter, r *http.Request) (any, error) {
	root, _, err := p.appRoot(r.PathValue("app"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name, err := cleanPath(r.URL.Query().Get("path"))
	if err != nil {
		return nil, err
	}
	// Check before opening: opening a pipe planted by an app would block.
	fi, err := root.Stat(name)
	if err != nil {
		return nil, fileErr(err)
	}
	if !fi.Mode().IsRegular() {
		return nil, bad("not a regular file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, fileErr(err)
	}
	defer f.Close()
	sendFile(w, r, f, fi)
	return nil, errHandled
}

// sendFile always downloads: app files never render on the panel's own origin.
func sendFile(w http.ResponseWriter, r *http.Request, f io.ReadSeeker, fi fs.FileInfo) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(fi.Name()))
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

func (p *Panel) apiFilePut(w http.ResponseWriter, r *http.Request) (any, error) {
	root, a, err := p.appRoot(r.PathValue("app"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name, err := cleanPath(r.URL.Query().Get("path"))
	if err != nil {
		return nil, err
	}
	if fi, err := root.Stat(name); err == nil && !fi.Mode().IsRegular() {
		return nil, bad("not a regular file")
	}
	p.log(r, "file saved", a.Name+": "+name)
	return nil, fileErr(p.saveFile(root, a, name, http.MaxBytesReader(w, r.Body, maxUpload)))
}

func (p *Panel) apiFileOp(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Op, Path, To string }
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	root, a, err := p.appRoot(r.PathValue("app"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name, err := cleanPath(in.Path)
	if err != nil {
		return nil, err
	}
	// The top folders belong to the panel; removing them would break the app.
	if !strings.ContainsRune(name, filepath.Separator) {
		return nil, bad("this folder is managed by the panel")
	}
	p.log(r, "file "+in.Op, a.Name+": "+name)
	switch in.Op {
	case "mkdir":
		if err := root.Mkdir(name, 0o755); err != nil {
			return nil, fileErr(err)
		}
		return nil, ownPath(root, a, name)
	case "delete":
		if name == filepath.Join("releases", a.Current) {
			return nil, bad("this release is live")
		}
		return nil, fileErr(root.RemoveAll(name))
	case "rename":
		to, err := cleanPath(in.To)
		if err != nil {
			return nil, err
		}
		if !strings.ContainsRune(to, filepath.Separator) {
			return nil, bad("this folder is managed by the panel")
		}
		if _, err := root.Lstat(to); err == nil {
			return nil, bad("%s already exists", in.To)
		}
		return nil, fileErr(root.Rename(name, to))
	}
	return nil, bad("unknown operation")
}

func (p *Panel) apiBackupGet(w http.ResponseWriter, r *http.Request) (any, error) {
	name, file := r.PathValue("app"), r.PathValue("file")
	if !reBackup.MatchString(file) || !reName.MatchString(name) {
		return nil, bad("unknown backup")
	}
	f, err := os.Open(p.dir.p("backups", name, file))
	if err != nil {
		return nil, bad("unknown backup")
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	sendFile(w, r, f, fi)
	return nil, errHandled
}

// ---- plugins ----

func (p *Panel) apiPluginAdd(w http.ResponseWriter, r *http.Request) (any, error) {
	file, repo := "", ""
	if r.Header.Get("Content-Type") == "application/zip" {
		var err error
		if file, err = p.upload(w, r); err != nil {
			return nil, err
		}
		defer os.Remove(file)
	} else {
		var in struct{ Repo string }
		if err := readJSON(w, r, &in); err != nil {
			return nil, err
		}
		repo = strings.TrimSpace(in.Repo)
	}
	pl, err := p.addPlugin(r.Context(), file, repo)
	if err != nil {
		return nil, err
	}
	p.log(r, "plugin added", pl.ID)
	return pl, nil
}

func (p *Panel) apiPluginDel(w http.ResponseWriter, r *http.Request) (any, error) {
	id := r.PathValue("id")
	pl, err := p.plugin(id)
	if err != nil {
		return nil, err
	}
	if pl.Builtin {
		return nil, bad("built-in plugins cannot be removed")
	}
	for n, a := range p.st.view().Apps {
		if a.Plugin == id {
			return nil, bad("%s still uses this plugin", n)
		}
	}
	p.log(r, "plugin removed", id)
	return nil, os.RemoveAll(p.dir.p("plugins", id))
}
