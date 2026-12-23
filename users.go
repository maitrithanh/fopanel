package main

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// User is one person who can sign in.
type User struct {
	Name       string `json:"name"`
	Hash       string `json:"hash"`
	TOTPSecret string `json:"totpSecret"`
	Role       string `json:"role"` // admin | deployer | viewer
	// AllApps is a field of its own so that an empty Apps list means "no apps",
	// never "every app": deleting someone's last app must not widen their access.
	AllApps    bool     `json:"allApps"`
	Apps       []string `json:"apps"`
	MustChange bool     `json:"mustChange"` // still on the password an admin handed out
}

// perm is what a route needs. Every route names one; see buildPanelHandler.
type perm int

const (
	permFirst  perm = iota // signed in, even before replacing a handed-out password
	permSelf               // signed in
	permView               // see an app and its logs
	permDeploy             // ship code to an app, start and stop it
	permAdmin              // everything else: secrets, files, commands, settings, people
)

var (
	roles      = map[string]perm{"viewer": permView, "deployer": permDeploy, "admin": permAdmin}
	reUser     = regexp.MustCompile(`^[a-z][a-z0-9._-]{1,31}$`)
	errNoUser  = userError("account not found")
	errNotYou  = userError("your role does not allow this")
	errRenewPw = userError("choose your own password first")
)

func (u *User) sees(app string) bool {
	return u.Role == "admin" || u.AllApps || slices.Contains(u.Apps, app)
}

// allow answers nil when u may use a route that needs need, on app when it names one.
func (u *User) allow(need perm, app string) error {
	if u.MustChange && need != permFirst {
		return errRenewPw
	}
	if need > permSelf && roles[u.Role] < need {
		return errNotYou
	}
	if app != "" && !u.sees(app) {
		return errNoApp // the same answer as for an app that does not exist
	}
	return nil
}

type userKey struct{}

// userOf returns who sent the request; an empty User, which may do nothing, if no one signed in.
func userOf(r *http.Request) *User {
	if u, ok := r.Context().Value(userKey{}).(*User); ok {
		return u
	}
	return &User{}
}

func withUser(r *http.Request, u *User) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), userKey{}, u))
}

func (st *Store) user(name string) *User {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return clone(st.s.Users[name]) // nil when there is no such user
}

type userView struct {
	Name       string   `json:"name"`
	Role       string   `json:"role"`
	AllApps    bool     `json:"allApps"`
	Apps       []string `json:"apps"`
	TOTP       bool     `json:"totp"`
	MustChange bool     `json:"mustChange"`
}

func viewUser(u *User) userView {
	return userView{u.Name, u.Role, u.AllApps, append([]string{}, u.Apps...), u.TOTPSecret != "", u.MustChange}
}

// forUser is the app as someone without admin rights sees it. It copies the
// safe fields one by one, so a field added later stays hidden until listed.
func (a *App) forUser(u *User) *App {
	if u.Role == "admin" {
		return a
	}
	repo := a.Repo
	if p, err := url.Parse(repo); err == nil && p.User != nil && p.Scheme == "https" {
		p.User = nil // may hold an access token
		repo = p.String()
	}
	return &App{Name: a.Name, Stopped: a.Stopped, Current: a.Current, CurPort: a.CurPort, Releases: a.Releases, Plugin: a.Plugin,
		AppConfig: AppConfig{Kind: a.Kind, Domains: a.Domains, TLS: a.TLS, Repo: repo, Branch: a.Branch}}
}

// ---- accounts API, admin only ----

type access struct {
	Role    string   `json:"role"`
	AllApps bool     `json:"allApps"`
	Apps    []string `json:"apps"`
}

func (in access) apply(s *State, u *User) error {
	if roles[in.Role] == 0 {
		return bad("unknown role %q", in.Role)
	}
	apps := []string{}
	for _, a := range in.Apps {
		if s.Apps[a] == nil {
			return bad("app %q does not exist", a)
		}
		if !slices.Contains(apps, a) {
			apps = append(apps, a)
		}
	}
	u.Role, u.AllApps, u.Apps = in.Role, in.AllApps || in.Role == "admin", apps
	if u.AllApps {
		u.Apps = []string{}
	}
	return nil
}

func needAdmin(s *State) error {
	for _, u := range s.Users {
		if u.Role == "admin" {
			return nil
		}
	}
	return bad("at least one administrator must remain")
}

func (p *Panel) apiUsers(w http.ResponseWriter, r *http.Request) (any, error) {
	out := []userView{}
	for _, u := range p.st.view().Users {
		out = append(out, viewUser(u))
	}
	slices.SortFunc(out, func(a, b userView) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// A new or reset account gets a random password, shown once, that its owner must replace.
func (p *Panel) apiUserAdd(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name string `json:"name"`
		access
	}
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	if !reUser.MatchString(in.Name) {
		return nil, bad("account name: 2 to 32 characters, a-z 0-9 . _ -, starting with a letter")
	}
	pw := randToken(15)
	h, err := hashPassword(pw)
	if err != nil {
		return nil, err
	}
	err = p.st.update(func(s *State) error {
		if s.Users[in.Name] != nil {
			return bad("%s already exists", in.Name)
		}
		u := &User{Name: in.Name, Hash: h, MustChange: true}
		s.Users[in.Name] = u
		return in.apply(s, u)
	})
	if err != nil {
		return nil, err
	}
	p.log(r, "account added", in.Name+" ("+in.Role+")")
	return map[string]string{"password": pw}, nil
}

func (p *Panel) editUser(r *http.Request, fn func(*State, *User) error) error {
	name := r.PathValue("user")
	if name == userOf(r).Name {
		return bad("use your own account page, or ask another administrator")
	}
	return p.st.update(func(s *State) error {
		u := s.Users[name]
		if u == nil {
			return errNoUser
		}
		if err := fn(s, u); err != nil {
			return err
		}
		return needAdmin(s)
	})
}

func (p *Panel) apiUserSave(w http.ResponseWriter, r *http.Request) (any, error) {
	var in access
	if err := readJSON(w, r, &in); err != nil {
		return nil, err
	}
	if err := p.editUser(r, in.apply); err != nil {
		return nil, err
	}
	p.log(r, "account changed", r.PathValue("user")+" ("+in.Role+")")
	return nil, nil
}

func (p *Panel) apiUserReset(w http.ResponseWriter, r *http.Request) (any, error) {
	pw := randToken(15)
	h, err := hashPassword(pw)
	if err != nil {
		return nil, err
	}
	err = p.editUser(r, func(_ *State, u *User) error {
		u.Hash, u.TOTPSecret, u.MustChange = h, "", true
		return nil
	})
	if err != nil {
		return nil, err
	}
	p.log(r, "account reset", r.PathValue("user"))
	return map[string]string{"password": pw}, nil
}

func (p *Panel) apiUserDel(w http.ResponseWriter, r *http.Request) (any, error) {
	err := p.editUser(r, func(s *State, u *User) error { delete(s.Users, u.Name); return nil })
	if err != nil {
		return nil, err
	}
	p.log(r, "account removed", r.PathValue("user"))
	return nil, nil
}
