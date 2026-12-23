package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	cookieName  = "__Host-fopanel"
	sessionIdle = 2 * time.Hour
	sessionMax  = 24 * time.Hour
	maxFails    = 5  // per address and account name
	maxIPFails  = 20 // per address, over all names
	lockFor     = 15 * time.Minute
)

// session remembers the password hash it was opened with, so a changed, reset
// or deleted account ends its sessions without anyone having to find them.
type session struct {
	user, hash    string
	created, seen time.Time
}

type attempt struct {
	n     int
	until time.Time
}

type Auth struct {
	st       *Store
	mu       sync.Mutex
	sessions map[[32]byte]*session // keyed by hash: a memory dump does not leak tokens
	fails    map[string]*attempt
	lastStep map[string]uint64 // last accepted TOTP step per secret, blocks replays
	hashing  chan struct{}
}

func newAuth(st *Store) *Auth {
	return &Auth{st: st, sessions: map[[32]byte]*session{}, fails: map[string]*attempt{}, lastStep: map[string]uint64{}, hashing: make(chan struct{}, 2)}
}

var bcryptCost = 12 // lowered in tests only

func hashPassword(p string) (string, error) {
	if len(p) < 12 {
		return "", bad("password needs at least 12 characters")
	}
	if len(p) > 72 {
		return "", bad("password can be at most 72 bytes")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcryptCost)
	return string(h), err
}

// Compared against when the name is unknown, so the answer takes as long either way.
var noHash = sync.OnceValue(func() string { h, _ := hashPassword(randToken(15)); return h })

func (a *Auth) checkPassword(u *User, p string) bool {
	hash := noHash()
	if u != nil {
		hash = u.Hash
	}
	a.hashing <- struct{}{} // bcrypt is slow on purpose; cap how much CPU a flood can take
	defer func() { <-a.hashing }()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil && u != nil
}

func totpAt(secret string, step uint64) string {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil || len(key) == 0 {
		return ""
	}
	m := hmac.New(sha1.New, key)
	binary.Write(m, binary.BigEndian, step)
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0xf
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:])&0x7fffffff)%1000000)
}

func (a *Auth) checkTOTP(secret, code string) bool {
	now := uint64(time.Now().Unix() / 30)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range []uint64{now - 1, now, now + 1} { // one step of clock drift either way
		want := totpAt(secret, s)
		if want != "" && s > a.lastStep[secret] && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			a.lastStep[secret] = s
			return true
		}
	}
	return false
}

func newTOTPSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

// ipKey groups IPv6 by /64, since one client owns a whole /64.
func ipKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}

// takeAttempt counts the attempt before the password is checked, so parallel
// requests cannot slip past the limit. passed takes it back.
func (a *Auth) takeAttempt(ip, name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for key, f := range a.fails {
		if now.After(f.until) {
			delete(a.fails, key)
		}
	}
	limits := map[string]int{ipKey(ip): maxIPFails, ipKey(ip) + "|" + name: maxFails}
	for k, max := range limits {
		if f := a.fails[k]; f != nil && f.n >= max {
			return false
		}
	}
	for k := range limits {
		f := a.fails[k]
		if f == nil {
			f = &attempt{}
			a.fails[k] = f
		}
		f.n++
		f.until = now.Add(lockFor)
	}
	return true
}

// passed clears the count of this name only. Were the whole address cleared,
// someone with a small account could sign in between guesses at a bigger one.
func (a *Auth) passed(ip, name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.fails, ipKey(ip)+"|"+name)
	if f := a.fails[ipKey(ip)]; f != nil && f.n > 0 {
		f.n--
	}
}

// confirm asks a signed-in user for their password again.
func (a *Auth) confirm(r *http.Request, password string) error {
	ip, u := clientIP(r), userOf(r)
	if !a.takeAttempt(ip, u.Name) {
		return errTooMany
	}
	if !a.checkPassword(u, password) {
		return bad("current password is wrong")
	}
	a.passed(ip, u.Name)
	return nil
}

var errTooMany = userError("too many attempts, wait 15 minutes")

func (a *Auth) login(ip, name, password, code string) (string, error) {
	if !reUser.MatchString(name) {
		name = "" // no such account; one bucket keeps junk names from filling memory
	}
	if !a.takeAttempt(ip, name) {
		return "", errTooMany
	}
	u := a.st.user(name)
	if !a.checkPassword(u, password) {
		return "", bad("wrong name, password or code")
	}
	if u.TOTPSecret != "" {
		if code == "" {
			return "", bad("code required")
		}
		if !a.checkTOTP(u.TOTPSecret, code) {
			return "", bad("wrong name, password or code")
		}
	}
	a.passed(ip, name)
	a.mu.Lock()
	defer a.mu.Unlock()
	tok := randToken(32)
	now := time.Now()
	for k, s := range a.sessions {
		if s.expired(now) {
			delete(a.sessions, k)
		}
	}
	a.sessions[sha256.Sum256([]byte(tok))] = &session{u.Name, u.Hash, now, now}
	return tok, nil
}

func (s *session) expired(now time.Time) bool {
	return now.Sub(s.seen) > sessionIdle || now.Sub(s.created) > sessionMax
}

// user returns who a request comes from, with their rights as of now, or nil.
func (a *Auth) user(r *http.Request) *User {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	k := sha256.Sum256([]byte(c.Value))
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[k]
	now := time.Now()
	if s == nil {
		return nil
	}
	u := a.st.user(s.user)
	if u == nil || u.Hash != s.hash || s.expired(now) {
		delete(a.sessions, k)
		return nil
	}
	s.seen = now
	return u
}

func (a *Auth) logout(r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		a.mu.Lock()
		delete(a.sessions, sha256.Sum256([]byte(c.Value)))
		a.mu.Unlock()
	}
}

func setCookie(w http.ResponseWriter, tok string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", MaxAge: age,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func ipAllowed(list []string, ip string) bool {
	if len(list) == 0 {
		return true
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	for _, s := range list {
		if p, err := parsePrefix(s); err == nil && p.Contains(a) {
			return true
		}
	}
	return false
}

func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// ---- audit log ----

type auditEntry struct {
	At     time.Time `json:"at"`
	IP     string    `json:"ip"`
	User   string    `json:"user"` // empty for the panel itself, webhooks and failed logins
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

var auditMu sync.Mutex

func (p *Panel) audit(ip, action, detail string) { p.auditAs("", ip, action, detail) }

// log records what the signed-in user did.
func (p *Panel) log(r *http.Request, action, detail string) {
	p.auditAs(userOf(r).Name, clientIP(r), action, detail)
}

func (p *Panel) auditAs(user, ip, action, detail string) {
	b, _ := json.Marshal(auditEntry{time.Now(), ip, user, action, detail})
	auditMu.Lock()
	defer auditMu.Unlock()
	path := p.dir.p("logs", "audit.jsonl")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 5<<20 {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

func (p *Panel) auditTail(n int) []auditEntry {
	b, _, _ := tailFile(p.dir.p("logs", "audit.jsonl"), -1, 256<<10)
	out := []auditEntry{}
	lines := strings.Split(string(b), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		var e auditEntry
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}
