package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

const hookPath = "/.well-known/fopanel/deploy"

type route struct {
	app  string
	tls  string
	cert *tls.Certificate
	h    http.Handler
}

// rebuildRoutes turns the state into a lookup table that requests read without locks.
func (p *Panel) rebuildRoutes() {
	p.routeMu.Lock()
	defer p.routeMu.Unlock()
	m := map[string]*route{}
	for name, a := range p.st.view().Apps {
		if len(a.Domains) == 0 {
			continue
		}
		r := &route{app: name, tls: a.TLS, h: p.appHandler(a)}
		if a.TLS == "custom" {
			if b, err := os.ReadFile(p.dir.p("certs", name+".pem")); err == nil {
				if c, err := tls.X509KeyPair(b, b); err == nil {
					r.cert = &c
				}
			}
		}
		for _, d := range a.Domains {
			m[d] = r
		}
	}
	p.routes.Store(&m)
}

func (p *Panel) route(host string) *route {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return (*p.routes.Load())[strings.ToLower(strings.TrimSuffix(host, "."))]
}

func notice(code int, msg string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, msg, code) })
}

func (p *Panel) appHandler(a *App) http.Handler {
	switch {
	case a.Stopped:
		return notice(503, "This site is stopped.")
	case a.Kind == "proxy":
		u, err := url.Parse(a.Target)
		if err != nil {
			return notice(502, "Bad proxy target.")
		}
		return p.proxyTo(u)
	case a.Current == "":
		return notice(503, "This site has not been deployed yet.")
	case a.Kind == "static":
		root, err := os.OpenRoot(p.dir.release(a.Name, a.Current))
		if err != nil {
			return notice(503, "Site files are missing.")
		}
		if a.Public != "" {
			// Opened through the release root, so a symlinked folder cannot escape it.
			// The parent is closed by its finalizer once unreferenced.
			if root, err = root.OpenRoot(filepath.FromSlash(a.Public)); err != nil {
				return notice(503, "The public folder does not exist in this release.")
			}
		}
		return staticSite(root.FS(), a.SPA)
	case a.Kind == "worker" || a.CurPort == 0:
		return notice(404, "Not found")
	}
	h, n := p.proxyTo(&url.URL{Scheme: "http", Host: "localhost:" + strconv.Itoa(a.CurPort)}), p.inflight(a.CurPort)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		defer n.Add(-1)
		h.ServeHTTP(w, r)
	})
}

func (p *Panel) proxyTo(u *url.URL) http.Handler {
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsPrivate()))
	return &httputil.ReverseProxy{
		Transport: p.transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			r.SetXForwarded() // replaces whatever the visitor sent
			r.Out.Header.Set("X-Real-IP", clientIP(r.In))
			if local {
				r.Out.Host = r.In.Host
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, context.Canceled) {
				http.Error(w, "The app is not answering.", http.StatusBadGateway)
			}
		},
	}
}

func staticSite(fsys fs.FS, spa bool) http.Handler {
	files := http.FileServerFS(siteFS{fsys})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if spa {
			name := strings.Trim(path.Clean(r.URL.Path), "/")
			if name != "" && path.Ext(name) == "" {
				if _, err := fs.Stat(siteFS{fsys}, name); err != nil {
					r2 := r.Clone(r.Context())
					r2.URL.Path = "/"
					files.ServeHTTP(w, r2)
					return
				}
			}
		}
		files.ServeHTTP(w, r)
	})
}

// siteFS hides dot files (.env, .git) and folder listings.
type siteFS struct{ fs.FS }

func (s siteFS) Open(name string) (fs.File, error) {
	for seg := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(seg, ".") && seg != "." && seg != ".well-known" {
			return nil, fs.ErrNotExist
		}
	}
	f, err := s.FS.Open(name)
	if err != nil {
		return nil, fs.ErrNotExist
	}
	fi, err := f.Stat()
	if err != nil || (!fi.IsDir() && !fi.Mode().IsRegular()) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	if fi.IsDir() {
		if _, err := fs.Stat(s.FS, path.Join(name, "index.html")); err != nil {
			f.Close()
			return nil, fs.ErrNotExist
		}
	}
	return f, nil
}

// ---- listeners ----

func (p *Panel) siteHandler(secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(host)
		if d := p.panelDomain(); d != "" && host == d {
			if !secure {
				p.toHTTPS(w, r, host)
				return
			}
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
			p.panelHandler.ServeHTTP(w, r)
			return
		}
		rt := p.route(host)
		if rt == nil {
			http.Error(w, "No site here.", http.StatusNotFound)
			return
		}
		if !secure && rt.tls != "off" && p.httpsOK.Load() {
			p.toHTTPS(w, r, host)
			return
		}
		if r.URL.Path == hookPath {
			p.hook(w, r, rt.app)
			return
		}
		rt.h.ServeHTTP(w, r)
	})
}

func (p *Panel) panelDomain() string {
	p.st.mu.RLock()
	defer p.st.mu.RUnlock()
	return p.st.s.Settings.PanelDomain
}

func (p *Panel) toHTTPS(w http.ResponseWriter, r *http.Request, host string) {
	if _, port, err := net.SplitHostPort(p.opt.https); err == nil && port != "443" {
		host = net.JoinHostPort(host, port)
	}
	http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
}

func (p *Panel) setupTLS() error {
	p.acme = &autocert.Manager{
		Prompt: autocert.AcceptTOS,
		Cache:  autocert.DirCache(p.dir.p("acme")),
		HostPolicy: func(_ context.Context, host string) error {
			if rt := p.route(host); (rt != nil && rt.tls == "auto") || (host != "" && host == p.panelDomain()) {
				return nil
			}
			return fmt.Errorf("%s is not configured", host)
		},
	}
	if p.opt.acmeURL != "" {
		p.acme.Client = &acme.Client{DirectoryURL: p.opt.acmeURL}
	}
	c, err := selfSigned(p.dir.p("certs", "_panel.pem"))
	p.selfCert = c
	return err
}

func (p *Panel) siteTLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1", acme.ALPNProto},
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := strings.ToLower(strings.TrimSuffix(h.ServerName, "."))
			rt := p.route(name)
			if rt != nil && rt.tls == "custom" {
				if rt.cert == nil {
					return nil, errors.New("no certificate uploaded")
				}
				return rt.cert, nil
			}
			if (rt == nil || rt.tls != "auto") && (name == "" || name != p.panelDomain()) {
				return nil, errors.New("unknown site")
			}
			c, err := p.acme.GetCertificate(h)
			if err != nil {
				p.certErr.Store(name, err.Error())
			} else {
				p.certErr.Delete(name)
			}
			return c, err
		}}
}

func (p *Panel) panelTLS() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"},
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if d := p.panelDomain(); d != "" && strings.EqualFold(h.ServerName, d) {
				if c, err := p.acme.GetCertificate(h); err == nil {
					return c, nil
				}
			}
			return p.selfCert, nil
		}}
}

// warmCert requests certificates right away instead of on the first visit, so
// problems show up in the panel while the admin is still looking.
func (p *Panel) warmCert(domains []string) {
	if !p.httpOK.Load() && !p.httpsOK.Load() {
		return
	}
	get := p.siteTLS().GetCertificate
	for _, d := range domains {
		go get(&tls.ClientHelloInfo{ServerName: d, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
			SupportedCurves: []tls.CurveID{tls.CurveP256}, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}})
	}
}

type certInfo struct {
	Domain  string     `json:"domain"`
	Expires *time.Time `json:"expires"`
	Error   string     `json:"error"`
}

func (p *Panel) certs(a *App) []certInfo {
	out := []certInfo{}
	if a.TLS == "off" {
		return out
	}
	for _, d := range a.Domains {
		ci := certInfo{Domain: d}
		file := p.dir.p("acme", d)
		if a.TLS == "custom" {
			file = p.dir.p("certs", a.Name+".pem")
		}
		b, _ := os.ReadFile(file)
		for blk, rest := pem.Decode(b); blk != nil; blk, rest = pem.Decode(rest) {
			if blk.Type == "CERTIFICATE" {
				if c, err := x509.ParseCertificate(blk.Bytes); err == nil {
					ci.Expires = &c.NotAfter
				}
				break
			}
		}
		if e, ok := p.certErr.Load(d); ok {
			ci.Error = e.(string)
		}
		out = append(out, ci)
	}
	return out
}

func selfSigned(file string) (*tls.Certificate, error) {
	if b, err := os.ReadFile(file); err == nil {
		if c, err := tls.X509KeyPair(b, b); err == nil && c.Leaf != nil && time.Until(c.Leaf.NotAfter) > 30*24*time.Hour {
			return &c, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	host, _ := os.Hostname()
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "fopanel"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(2, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{"localhost"}, IPAddresses: localIPs()}
	if validDomain(strings.ToLower(host)) {
		t.DNSNames = append(t.DNSNames, strings.ToLower(host))
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})...)
	if err := writeAtomic(file, b); err != nil {
		return nil, err
	}
	c, err := tls.X509KeyPair(b, b)
	return &c, err
}

func localIPs() []net.IP {
	var out []net.IP
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLinkLocalUnicast() {
			out = append(out, n.IP)
		}
	}
	return out
}

func fingerprint(c *tls.Certificate) string {
	s := sha256.Sum256(c.Certificate[0])
	return strings.ToUpper(strings.TrimSuffix(strings.Join(splitN(hex.EncodeToString(s[:]), 2), ":"), ":"))
}

func splitN(s string, n int) []string {
	var out []string
	for ; len(s) > n; s = s[n:] {
		out = append(out, s[:n])
	}
	return append(out, s)
}

// ---- push to deploy ----

func (p *Panel) hook(w http.ResponseWriter, r *http.Request, name string) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	a, ok := p.st.app(name)
	if err != nil || !ok || !hookSigned(r.Header, body, a.HookSecret) {
		http.Error(w, "bad signature", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		if v, err := url.ParseQuery(string(body)); err == nil {
			body = []byte(v.Get("payload"))
		}
	}
	var ev struct {
		Ref string `json:"ref"`
	}
	json.Unmarshal(body, &ev)
	branch, isPush := strings.CutPrefix(ev.Ref, "refs/heads/")
	if !isPush || a.Repo == "" || (a.Branch != "" && branch != a.Branch) {
		fmt.Fprintln(w, "ignored")
		return
	}
	p.audit(clientIP(r), "push deploy", name)
	p.queueDeploy(name)
	w.WriteHeader(http.StatusAccepted)
	fmt.Fprintln(w, "deploying")
}

func hookSigned(h http.Header, body []byte, secret string) bool {
	if secret == "" {
		return false
	}
	if t := h.Get("X-Gitlab-Token"); t != "" {
		return subtle.ConstantTimeCompare([]byte(t), []byte(secret)) == 1
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	got, err := hex.DecodeString(strings.TrimPrefix(h.Get("X-Hub-Signature-256"), "sha256="))
	return err == nil && hmac.Equal(got, m.Sum(nil))
}

// queueDeploy runs at most one deploy and remembers at most one more, so a
// burst of pushes ends with the newest commit live.
func (p *Panel) queueDeploy(name string) {
	v, _ := p.queues.LoadOrStore(name, make(chan struct{}, 1))
	q := v.(chan struct{})
	select {
	case q <- struct{}{}:
	default:
		return // one is already waiting and will pick up this commit
	}
	go func() {
		mu := p.lockFor(name)
		mu.Lock()
		defer mu.Unlock()
		<-q
		if err := p.deployLocked(name, source{}); err != nil {
			p.audit("webhook", "deploy failed", name+": "+err.Error())
		}
	}()
}
