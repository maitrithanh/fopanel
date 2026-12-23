package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func testPanel(t *testing.T) *Panel {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	p, err := newPanel(ctx, options{data: t.TempDir(), https: ":443"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.stopAll()
		cancel()
		p.logs.Range(func(_, l any) bool { l.(*rotLog).close(); return true })
	})
	return p
}

func addApp(t *testing.T, p *Panel, name string, c AppConfig) {
	t.Helper()
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	if err := p.st.update(func(s *State) error {
		s.Apps[name] = &App{Name: name, AppConfig: c, HookSecret: "s3cret"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p.rebuildRoutes()
}

func makeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "a.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for n, b := range files {
		w, _ := z.Create(n)
		w.Write([]byte(b))
	}
	z.Close()
	f.Close()
	return f.Name()
}

func fetch(p *Panel, host, path string) (int, string) {
	r := httptest.NewRequest("GET", "http://"+host+path, nil)
	w := httptest.NewRecorder()
	p.siteHandler(true).ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestValidation(t *testing.T) {
	t.Parallel()
	for _, r := range []string{"file:///etc", "ext::sh -c id", "-oProxyCommand=x", "http://h/x", "ssh://-oProxyCommand=x/y", "git@-host:x", "/etc"} {
		if validRepo(r) == nil {
			t.Errorf("repo %q accepted", r)
		}
	}
	for _, r := range []string{"https://github.com/a/b.git", "git@github.com:a/b.git", "ssh://git@host:22/a.git"} {
		if err := validRepo(r); err != nil {
			t.Errorf("repo %q: %v", r, err)
		}
	}
	for _, c := range []AppConfig{
		{Kind: "static", Public: "../x"}, {Kind: "static", Domains: []string{"a b"}}, {Kind: "static", Domains: []string{"1.2.3.4"}},
		{Kind: "process"}, {Kind: "static", Branch: "--upload-pack=x"}, {Kind: "proxy", Target: "file:///x"},
		{Kind: "static", Env: map[string]string{"A=B": "x"}}, {Kind: "static", Crons: []Cron{{"* * *", "x"}}},
	} {
		if c.validate() == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestCron(t *testing.T) {
	t.Parallel()
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	for _, c := range []struct {
		spec, when string
		want       bool
	}{
		{"*/15 * * * *", "2026-01-05 10:30", true}, {"*/15 * * * *", "2026-01-05 10:31", false},
		{"0 3 * * 7", "2026-01-04 03:00", true}, {"0 3 * * 1-5", "2026-01-04 03:00", false},
		{"0 0 1 * 1", "2026-01-05 00:00", true}, {"0 0 1 * 1", "2026-01-06 00:00", false},
	} {
		s, err := parseCron(c.spec)
		if err != nil || s.match(at(c.when)) != c.want {
			t.Errorf("%s at %s: want %v (%v)", c.spec, c.when, c.want, err)
		}
	}
	for _, s := range []string{"60 * * * *", "* * * * 8", "*/0 * * * *", "5-1 * * * *", "a * * * *", ""} {
		if _, err := parseCron(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestTOTP(t *testing.T) { // RFC 6238 vector, last six digits
	t.Parallel()
	if got := totpAt("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", 59/30); got != "287082" {
		t.Fatal(got)
	}
	a := newAuth(&Store{})
	code := totpAt("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", uint64(time.Now().Unix()/30))
	if !a.checkTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", code) || a.checkTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", code) {
		t.Fatal("a code must work exactly once")
	}
}

func TestPanelAuth(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	h, _ := hashPassword("correct horse battery")
	p.st.update(func(s *State) error {
		s.Users["admin"] = &User{Name: "admin", Hash: h, Role: "admin", AllApps: true}
		return nil
	})
	do := func(method, path, body, cookie string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://panel:9443"+path, strings.NewReader(body))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		p.panelHandler.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/api/overview", "/api/settings", "/api/apps/x/file?path=data/x", "/api/audit"} {
		if c := do("GET", path, "", "").Code; c != 401 {
			t.Errorf("%s without login: %d", path, c)
		}
	}
	w := do("POST", "/api/login", `{"name":"admin","password":"correct horse battery"}`, "")
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	ck := w.Result().Cookies()[0]
	if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteStrictMode {
		t.Error("weak cookie")
	}
	if c := do("GET", "/api/overview", "", ck.Value).Code; c != 200 {
		t.Error("overview", c)
	}
	create := `{"name":"x1","config":{"kind":"static"}}`
	if c := do("POST", "/api/apps", create, ck.Value, "Sec-Fetch-Site", "same-site").Code; c != 403 {
		t.Error("write from a sibling domain:", c)
	}
	if c := do("POST", "/api/apps", create, ck.Value, "Sec-Fetch-Site", "same-origin").Code; c != 200 {
		t.Error("create", c)
	}
	if c := do("PUT", "/api/settings", `{"panelDomain":"","allowIPs":["10.9.9.9"]}`, ck.Value).Code; c != 400 {
		t.Error("lock-out not refused", c)
	}
	do("POST", "/api/logout", "", ck.Value)
	if c := do("GET", "/api/overview", "", ck.Value).Code; c != 401 {
		t.Error("session survives logout", c)
	}
	for range maxFails {
		do("POST", "/api/login", `{"name":"admin","password":"nope"}`, "")
	}
	if w := do("POST", "/api/login", `{"name":"admin","password":"correct horse battery"}`, ""); w.Code != 400 {
		t.Error("no lockout after repeated failures")
	}
}

func TestStaticDeployAndRollback(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	addApp(t, p, "site", AppConfig{Kind: "static", Domains: []string{"site.test"}, SPA: true})
	if err := p.deploy("site", source{zip: makeZip(t, map[string]string{"repo/index.html": "one", "repo/.env": "SECRET", "repo/docs/a.txt": "a"})}); err != nil {
		t.Fatal(err)
	}
	if c, b := fetch(p, "site.test", "/"); c != 200 || b != "one" {
		t.Fatal(c, b)
	}
	if _, b := fetch(p, "site.test", "/some/route"); b != "one" {
		t.Error("SPA fallback:", b)
	}
	for _, path := range []string{"/.env", "/docs/", "/%2e%2e/%2e%2e/data", "/docs/../.env"} {
		if _, b := fetch(p, "site.test", path); strings.Contains(b, "SECRET") || strings.Contains(b, "a.txt") {
			t.Errorf("%s leaked: %s", path, b)
		}
	}
	if runtime.GOOS != "windows" {
		a, _ := p.st.app("site")
		if err := os.Symlink(p.dir.p("state.json"), filepath.Join(p.dir.release("site", a.Current), "leak.txt")); err != nil {
			t.Fatal(err)
		}
		if c, b := fetch(p, "site.test", "/leak.txt"); c != 404 {
			t.Error("symlink escaped:", c, b)
		}
		root, _, _ := p.appRoot("site")
		if f, err := root.Open("releases/" + a.Current + "/leak.txt"); err == nil {
			f.Close()
			t.Error("file manager followed a symlink out of the app")
		}
		root.Close()
	}
	first, _ := p.st.app("site")
	if err := p.deploy("site", source{zip: makeZip(t, map[string]string{"index.html": "two"})}); err != nil {
		t.Fatal(err)
	}
	if _, b := fetch(p, "site.test", "/"); b != "two" {
		t.Error(b)
	}
	if err := p.activate(p.ctx, first, first.Current, p.logFor("site")); err != nil {
		t.Fatal(err)
	}
	if _, b := fetch(p, "site.test", "/"); b != "one" {
		t.Error("rollback:", b)
	}
	if err := p.deploy("site", source{zip: makeZip(t, map[string]string{"../evil": "x"})}); err == nil {
		t.Error("zip slip accepted")
	}
}

// The test binary doubles as the deployed web app.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_APP") != "" {
		if os.Getenv("FAKE_APP") == "crash" {
			os.Exit(3)
		}
		http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			v, _ := os.ReadFile("version.txt")
			w.Write(append(v, " "+r.Header.Get("X-Forwarded-For")...))
		}))
		os.Exit(1)
	}
	bcryptCost = 4
	os.Exit(m.Run())
}

func TestProcessDeployKeepsServing(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	exe, _ := os.Executable()
	addApp(t, p, "web", AppConfig{Kind: "process", Domains: []string{"web.test"}, Start: `"` + exe + `"`, Env: map[string]string{"FAKE_APP": "1"}})
	if err := p.deploy("web", source{zip: makeZip(t, map[string]string{"version.txt": "v1"})}); err != nil {
		t.Fatal(err)
	}
	// Ask continuously during the second deploy: no request may fail.
	stop, failed := make(chan bool), make(chan string, 1)
	go func() {
		defer close(failed)
		for {
			select {
			case <-stop:
				return
			default:
				if c, b := fetch(p, "web.test", "/"); c != 200 {
					failed <- b
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	if err := p.deploy("web", source{zip: makeZip(t, map[string]string{"version.txt": "v2"})}); err != nil {
		t.Fatal(err)
	}
	close(stop)
	if b, bad := <-failed; bad {
		t.Error("request failed during deploy:", b)
	}
	if _, b := fetch(p, "web.test", "/"); b != "v2 192.0.2.1" {
		t.Error(b)
	}
	// A broken release must leave the old one live.
	p.st.updateApp("web", func(a *App) { a.Env["FAKE_APP"] = "crash" })
	if err := p.deploy("web", source{zip: makeZip(t, map[string]string{"version.txt": "v3"})}); err == nil {
		t.Error("crashing release accepted")
	}
	if _, b := fetch(p, "web.test", "/"); b != "v2 192.0.2.1" {
		t.Error("old release gone:", b)
	}
	// Backup and restore the data folder.
	f := filepath.Join(p.dir.data("web"), "db.txt")
	p.st.updateApp("web", func(a *App) { a.Env["FAKE_APP"] = "1" })
	os.WriteFile(f, []byte("good"), 0o600)
	file, err := p.backup("web")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte("damaged"), 0o600)
	if err := p.restore("web", file); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "good" {
		t.Errorf("restored %q", b)
	}
	if c, _ := fetch(p, "web.test", "/"); c != 200 {
		t.Error("app not running after restore")
	}
	if err := p.remove("web"); err != nil {
		t.Error(err)
	}
}

func TestHookSignature(t *testing.T) {
	t.Parallel()
	body := []byte(`{"ref":"refs/heads/main"}`)
	m := hmac.New(sha256.New, []byte("s"))
	m.Write(body)
	good := "sha256=" + hex.EncodeToString(m.Sum(nil))
	if !hookSigned(http.Header{"X-Hub-Signature-256": {good}}, body, "s") {
		t.Error("valid signature refused")
	}
	for _, h := range []http.Header{{}, {"X-Hub-Signature-256": {"sha256="}}, {"X-Hub-Signature-256": {good[:20]}}, {"X-Gitlab-Token": {"x"}}} {
		if hookSigned(h, body, "s") || hookSigned(h, body, "") {
			t.Errorf("accepted %v", h)
		}
	}
}

func TestComposePolicy(t *testing.T) {
	t.Parallel()
	rel, data := t.TempDir(), t.TempDir()
	check := func(svc, rest string) []string {
		out, err := checkCompose([]byte(`{"name":"x","services":{"a":`+svc+`}`+rest+`}`), "", rel, data)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	js := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	ok := `{"image":"x","command":null,"privileged":false,"ports":[{"host_ip":"127.0.0.1","published":"2","target":80}],"volumes":[{"type":"bind","source":` + js(filepath.Join(data, "db")) + `,"target":"/d"},{"type":"volume","source":"v","target":"/v"}]}`
	if i := check(ok, `,"volumes":{"v":{"name":"v"}}`); len(i) > 0 {
		t.Error(i)
	}
	for _, s := range []string{
		`{"privileged":true}`, `{"network_mode":"host"}`, `{"network_mode":"container:x"}`, `{"pid":"host"}`, `{"cap_add":["SYS_ADMIN"]}`, `{"devices":[{"source":"/dev/sda"}]}`,
		`{"security_opt":["seccomp:unconfined"]}`, `{"ports":[{"published":"80","target":80}]}`, `{"ports":[{"host_ip":"0.0.0.0","published":"80","target":80}]}`,
		`{"volumes":[{"type":"bind","source":"/","target":"/h"}]}`, `{"volumes":[{"type":"bind","source":"/var/run/docker.sock","target":"/s"}]}`,
		`{"volumes":[{"type":"bind","source":` + js(data+"/../x") + `,"target":"/h"}]}`, `{"volumes":[{"type":"bind","source":` + js(filepath.Join(rel, "up")) + `,"target":"/h"}]}`,
		`{"env_file":[{"path":"/etc/shadow"}]}`, `{"build":{"context":"/etc"}}`, `{"build":{"context":` + js(rel) + `,"ssh":["default"]}}`, `{"use_api_socket":true}`, `{"provider":{"type":"x"}}`,
	} {
		if len(check(s, "")) == 0 {
			t.Error("not flagged:", s)
		}
	}
	for _, r := range []string{`,"volumes":{"v":{"driver_opts":{"type":"none","o":"bind","device":"/"}}}`, `,"networks":{"n":{"external":true}}`, `,"secrets":{"s":{"file":"/etc/shadow"}}`} {
		if len(check(`{}`, r)) == 0 {
			t.Error("not flagged:", r)
		}
	}
	if runtime.GOOS != "windows" {
		os.Symlink("/etc", filepath.Join(rel, "conf"))
		if len(check(`{"volumes":[{"type":"bind","read_only":true,"source":`+js(filepath.Join(rel, "conf"))+`,"target":"/c"}]}`, "")) == 0 {
			t.Error("symlinked mount not flagged")
		}
	}
}

func TestPlugins(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	es, _ := builtinPlugins.ReadDir("plugins")
	if got := len(p.plugins()); got != len(es) {
		t.Fatalf("%d of %d built-in plugins load", got, len(es))
	}
	for _, pl := range p.plugins() {
		if pl.Logo == "" || pl.Website == "" || pl.Category == "" {
			t.Errorf("%s needs a logo, website and category", pl.ID)
		}
	}
	for _, u := range []string{"http://a.com/x.png", "https://*.com/x", "https://a.com/x; script-src *", "https://a.com/x 'unsafe-inline'", "https://a.com:8443/x", "https://a.com/x?y=1", "https://u@a.com/x", "https://localhost/x", "data:image/png,x"} {
		b, _ := json.Marshal(map[string]string{"id": "evil", "name": "Evil", "logo": u})
		if _, err := loadPlugin(fstest.MapFS{"plugin.json": {Data: b}, "compose.yaml": {}}); err == nil {
			t.Errorf("logo %q must be refused", u)
		}
	}
	pat := []Param{{Key: "DB", Pattern: "[a-z]+"}}
	if _, err := fillParams(pat, map[string]string{"DB": "a'; DROP"}); err == nil {
		t.Error("pattern not enforced")
	}
	z := makeZip(t, map[string]string{"plugin.json": `{"id":"mysql","name":"Fake"}`, "compose.yaml": "services: {}"})
	if _, err := p.addPlugin(p.ctx, z, ""); err == nil {
		t.Error("built-in plugin replaced")
	}
	z = makeZip(t, map[string]string{"p/plugin.json": `{"id":"my-app","name":"Mine"}`, "p/compose.yaml": "services: {}"})
	if _, err := p.addPlugin(p.ctx, z, ""); err != nil {
		t.Error(err)
	}
	if _, err := p.plugin("my-app"); err != nil {
		t.Error(err)
	}
}

func TestDotenv(t *testing.T) {
	t.Parallel()
	if got := string(dotenv(map[string]string{"A": "x\"$y\nz\\"})); got != `A="x\"\$y\nz\\"`+"\n" {
		t.Error(got)
	}
	if !bytes.Contains([]byte(unit), []byte("NoNewPrivileges=yes")) {
		t.Error("unit lost its hardening")
	}
}

func TestHistoryIsBounded(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	p.hist = make([]sample, sampleKeep)
	p.takeSample()
	h := p.history()
	if last := h[len(h)-1]; len(h) != sampleKeep || last.T == 0 || last.Mem <= 0 || last.Mem > 100 {
		t.Errorf("%d samples, last %+v", len(h), last)
	}
}

func TestUI(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		p.panelHandler.ServeHTTP(w, httptest.NewRequest("GET", "https://panel"+path, nil))
		return w
	}
	a, b := get("/"), get("/")
	csp := a.Header().Get("Content-Security-Policy")
	_, rest, ok := strings.Cut(csp, "'nonce-")
	nonce, _, _ := strings.Cut(rest, "'")
	if !ok || len(nonce) < 16 || !strings.Contains(a.Body.String(), nonce) || strings.Contains(b.Body.String(), nonce) {
		t.Error("page and CSP must share a nonce that changes per load:", csp)
	}
	if !strings.Contains(csp, "img-src 'self' data: https://about.gitea.com/gitea.svg ") {
		t.Error("plugin logos are not allowed by the CSP:", csp)
	}
	if strings.Contains(csp, "unsafe") {
		t.Error("CSP got weaker:", csp)
	}
	_, js, _ := strings.Cut(a.Body.String(), `src="/assets/`)
	js, _, _ = strings.Cut(js, `"`)
	if w := get("/assets/" + js); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Error("script:", js, w.Code, w.Header())
	}
	if c := get("/assets/none.js").Code; c != 404 {
		t.Error(c)
	}
}

// client signs in through the real handler and keeps the cookie.
type client struct {
	t      *testing.T
	p      *Panel
	ip     string
	cookie string
}

func (c *client) do(method, path, body string) (int, string) {
	c.t.Helper()
	r := httptest.NewRequest(method, "https://panel:9443"+path, strings.NewReader(body))
	if c.ip != "" {
		r.RemoteAddr = c.ip + ":1234"
	}
	if strings.HasPrefix(body, "PK") {
		r.Header.Set("Content-Type", "application/zip")
	}
	if c.cookie != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: c.cookie})
	}
	w := httptest.NewRecorder()
	c.p.panelHandler.ServeHTTP(w, r)
	for _, k := range w.Result().Cookies() {
		c.cookie = k.Value
	}
	return w.Code, w.Body.String()
}

func (c *client) login(name, pw string) int {
	code, _ := c.do("POST", "/api/login", fmt.Sprintf(`{"name":%q,"password":%q}`, name, pw))
	return code
}

const testPw = "correct horse battery"

func addUser(p *Panel, name, role string, all bool, apps ...string) {
	h, _ := hashPassword(testPw)
	p.st.update(func(s *State) error {
		s.Users[name] = &User{Name: name, Hash: h, Role: role, AllApps: all, Apps: apps}
		return nil
	})
}

func signedIn(t *testing.T, p *Panel, name string) *client {
	t.Helper()
	c := &client{t: t, p: p}
	if code := c.login(name, testPw); code != 200 {
		t.Fatal("login", name, code)
	}
	return c
}

func TestRoles(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	secret := AppConfig{Kind: "static", Env: map[string]string{"K": "envsecret"}, Repo: "https://bob:tokensecret@git.test/a.git", Build: "echo buildsecret", Crons: []Cron{{"0 0 1 1 *", "cronsecret"}}}
	addApp(t, p, "mine", secret)
	addApp(t, p, "other", secret)
	addUser(p, "root", "admin", true)
	addUser(p, "dev", "deployer", false, "mine")
	addUser(p, "eye", "viewer", false, "mine")
	addUser(p, "none", "deployer", false)
	addUser(p, "odd", "superuser", true)

	adminOnly := []string{
		"POST /api/apps", "PUT /api/apps/mine", "DELETE /api/apps/mine", "POST /api/apps/mine/backup", "POST /api/apps/mine/restore",
		"POST /api/apps/mine/exec", "POST /api/apps/mine/action", "PUT /api/apps/mine/cert", "GET /api/apps/mine/files", "GET /api/apps/mine/file",
		"PUT /api/apps/mine/file", "POST /api/apps/mine/files", "GET /api/apps/mine/backups", "GET /api/apps/mine/backups/x", "POST /api/plugins",
		"DELETE /api/plugins/x", "GET /api/settings", "PUT /api/settings", "GET /api/audit", "GET /api/users", "POST /api/users",
		"PUT /api/users/eye", "DELETE /api/users/eye", "POST /api/users/eye/reset",
	}
	deploy := []string{"deploy", "cancel", "start", "stop", "restart", "rollback"}
	for _, name := range []string{"dev", "eye", "none", "odd"} {
		c := signedIn(t, p, name)
		for _, route := range adminOnly {
			m, path, _ := strings.Cut(route, " ")
			if code, _ := c.do(m, path, "{}"); code != 403 {
				t.Errorf("%s: %s gave %d", name, route, code)
			}
		}
		for _, op := range deploy {
			code, body := c.do("POST", "/api/apps/other/"+op, "{}")
			if name == "odd" {
				continue // sees every app but has no known role; checked below
			}
			if code == 200 || (name != "eye" && !strings.Contains(body, "app not found")) {
				t.Errorf("%s: %s on another app: %d %s", name, op, code, body)
			}
			if name == "eye" {
				if code, _ := c.do("POST", "/api/apps/mine/"+op, "{}"); code != 403 {
					t.Errorf("viewer: %s gave %d", op, code)
				}
			}
		}
		for _, path := range []string{"/api/apps/other", "/api/apps/other/log"} {
			if code, _ := c.do("GET", path, ""); code == 200 {
				t.Errorf("%s reads %s", name, path)
			}
		}
	}
	if code, _ := signedIn(t, p, "odd").do("POST", "/api/apps/mine/stop", "{}"); code != 403 {
		t.Error("unknown role may deploy")
	}
	dev, eye := signedIn(t, p, "dev"), signedIn(t, p, "eye")
	for _, c := range []*client{dev, eye} {
		for _, path := range []string{"/api/overview", "/api/apps/mine"} {
			code, body := c.do("GET", path, "")
			if code != 200 || !strings.Contains(body, `"mine"`) {
				t.Errorf("%s: %d %s", path, code, body)
			}
			for _, leak := range []string{"envsecret", "tokensecret", "buildsecret", "cronsecret", "s3cret", `"other"`, "ssh-ed25519"} {
				if strings.Contains(body, leak) {
					t.Errorf("%s shows %s", path, leak)
				}
			}
		}
		if code, _ := c.do("GET", "/api/apps/mine/log?which=deploy", ""); code != 200 {
			t.Error("log", code)
		}
	}
	if code, body := dev.do("POST", "/api/apps/mine/stop", ""); code != 200 {
		t.Error("deployer cannot stop their app:", code, body)
	}
	if code, body := dev.do("POST", "/api/apps/mine/deploy", "PK"); !canIsolate() && (code != 400 || !strings.Contains(body, "administrator")) {
		t.Error("zip into an app that shares the panel's user:", code, body)
	}

	// Rights follow the account at once, in sessions already open.
	root := signedIn(t, p, "root")
	if code, b := root.do("PUT", "/api/users/dev", `{"role":"viewer","allApps":false,"apps":["mine"]}`); code != 200 {
		t.Fatal(b)
	}
	if code, _ := dev.do("POST", "/api/apps/mine/start", ""); code != 403 {
		t.Error("demoted user still deploys:", code)
	}
	if code, b := root.do("DELETE", "/api/apps/mine", ""); code != 200 {
		t.Fatal(b)
	}
	addApp(t, p, "mine", secret)
	if code, _ := eye.do("GET", "/api/apps/mine", ""); code == 200 {
		t.Error("a new app of the same name inherited access")
	}
	if _, b := eye.do("GET", "/api/overview", ""); !strings.Contains(b, `"apps":[]`) {
		t.Error("losing the last app widened access:", b)
	}
	if code, _ := root.do("DELETE", "/api/users/eye", ""); code != 200 {
		t.Error("delete", code)
	}
	if code, _ := eye.do("GET", "/api/overview", ""); code != 401 {
		t.Error("removed user still signed in:", code)
	}
	for _, x := range [][2]string{{"DELETE", ""}, {"PUT", `{"role":"viewer","allApps":true,"apps":[]}`}} {
		if code, _ := root.do(x[0], "/api/users/root", x[1]); code != 400 {
			t.Error("admin may lock themself out:", x[0], code)
		}
	}
}

func TestAccountLifecycle(t *testing.T) {
	t.Parallel()
	p := testPanel(t)
	addUser(p, "root", "admin", true)
	root := signedIn(t, p, "root")
	code, body := root.do("POST", "/api/users", `{"name":"Lan","role":"viewer","allApps":true,"apps":[]}`)
	var out struct{ Password string }
	json.Unmarshal([]byte(body), &out)
	if code != 200 || len(out.Password) < 16 {
		t.Fatal(code, body)
	}
	if _, b := root.do("GET", "/api/users", ""); strings.Contains(b, "$2a$") || strings.Contains(b, "hash") {
		t.Error("list shows hashes:", b)
	}
	for _, bad := range []string{`{"name":"lan","role":"viewer"}`, `{"name":"x y","role":"viewer"}`, `{"name":"bob","role":"god"}`, `{"name":"bob","role":"viewer","apps":["ghost"]}`} {
		if code, _ := root.do("POST", "/api/users", bad); code != 400 {
			t.Error("accepted", bad)
		}
	}
	lan := &client{t: t, p: p}
	if lan.login("lan", out.Password) != 200 {
		t.Fatal("handed-out password refused")
	}
	if code, _ := lan.do("GET", "/api/overview", ""); code != 403 {
		t.Error("handed-out password opens the panel:", code)
	}
	old := *lan
	if code, b := lan.do("POST", "/api/password", fmt.Sprintf(`{"current":%q,"next":%q}`, out.Password, testPw)); code != 200 {
		t.Fatal(b)
	}
	if code, _ := old.do("GET", "/api/me", ""); code != 401 {
		t.Error("session outlives the password:", code)
	}
	if lan.login("lan", testPw) != 200 {
		t.Fatal("new password refused")
	}
	if code, _ := lan.do("GET", "/api/overview", ""); code != 200 {
		t.Error(code)
	}
	if code, _ := root.do("POST", "/api/users/lan/reset", ""); code != 200 {
		t.Error("reset", code)
	}
	if code, _ := lan.do("GET", "/api/me", ""); code != 401 {
		t.Error("reset leaves the session open:", code)
	}
	if _, b := root.do("GET", "/api/audit", ""); !strings.Contains(b, `"user":"root","action":"account reset"`) {
		t.Error("audit names nobody:", b)
	}

	// Signing in to a small account must not refill guesses at a bigger one.
	addUser(p, "eve", "viewer", false)
	eve := &client{t: t, p: p, ip: "198.51.100.9"}
	for range maxFails {
		eve.login("root", "wrong password")
		if eve.login("eve", testPw) != 200 {
			t.Fatal("own account blocked")
		}
	}
	if eve.login("root", testPw) == 200 {
		t.Error("lockout reset through another account")
	}
	if (&client{t: t, p: p, ip: "198.51.100.10"}).login("root", testPw) != 200 {
		t.Error("lockout reaches other addresses")
	}
}

func TestOldStateBecomesAdmin(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(f, []byte(`{"passwordHash":"h","totpSecret":"s","nextUID":50007,"apps":{}}`), 0o600)
	st, err := openStore(f)
	if err != nil {
		t.Fatal(err)
	}
	if u := st.user("admin"); u == nil || u.Hash != "h" || u.TOTPSecret != "s" || u.Role != "admin" || !u.sees("x") {
		t.Fatalf("%+v", u)
	}
	st.update(func(*State) error { return nil })
	if b, _ := os.ReadFile(f); strings.Contains(string(b), "passwordHash") {
		t.Error("old fields kept")
	}
	if st, _ = openStore(f); st.user("admin") == nil || st.user("nobody") != nil {
		t.Error("admin lost after saving")
	}
}
