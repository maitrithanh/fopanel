package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed plugins
var builtinPlugins embed.FS

// A plugin is a folder with plugin.json and compose.yaml. It is data, not
// code: nothing in it ever runs on the host, only inside its own containers.
type Plugin struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Description text           `json:"description"`
	Logo        string         `json:"logo"`     // official image, loaded by the browser from its own site
	Website     string         `json:"website"`  // official site
	Category    string         `json:"category"` // database, website or tool
	Web         bool           `json:"web"`      // has a page worth giving a domain
	Service     string         `json:"service"`  // default for console and cron
	Params      []Param        `json:"params"`
	Actions     []PluginAction `json:"actions"`
	Builtin     bool           `json:"builtin"`
	fs          fs.FS
}

// rePublicURL is strict on purpose: logos go into the page's Content-Security-Policy,
// so a plugin must not be able to add a wildcard, a port, a query or a second directive.
var rePublicURL = regexp.MustCompile(`^https://[a-z0-9-]+(\.[a-z0-9-]+)+(/[A-Za-z0-9._~%/-]*)?$`)

// logoSources lists the exact logo addresses the interface may load.
func (p *Panel) logoSources() string {
	out := ""
	for _, pl := range p.plugins() {
		if pl.Logo != "" {
			out += " " + pl.Logo
		}
	}
	return out
}

// text is a string per language: {"vi": "...", "en": "..."}.
type text map[string]string

type Param struct {
	Key      string `json:"key"`
	Label    text   `json:"label"`
	Default  string `json:"default"`
	Pattern  string `json:"pattern"`
	Secret   bool   `json:"secret"`
	Generate bool   `json:"generate"` // panel fills in a random value when left empty
}

type PluginAction struct {
	ID      string   `json:"id"`
	Label   text     `json:"label"`
	Service string   `json:"service"`
	Params  []Param  `json:"params"`
	Command []string `json:"command"`
}

func loadPlugin(f fs.FS) (*Plugin, error) {
	b, err := fs.ReadFile(f, "plugin.json")
	if err != nil {
		return nil, bad("plugin.json is missing at the top of the plugin")
	}
	pl := &Plugin{fs: f}
	if err := json.Unmarshal(b, pl); err != nil {
		return nil, bad("plugin.json: %v", err)
	}
	pl.Builtin = false
	if !reName.MatchString(pl.ID) || pl.Name == "" {
		return nil, bad("plugin.json needs an id (a-z, 0-9, -) and a name")
	}
	for _, u := range []string{pl.Logo, pl.Website} {
		if u != "" && !rePublicURL.MatchString(u) {
			return nil, bad("logo and website must be plain https addresses")
		}
	}
	if _, err := fs.Stat(f, "compose.yaml"); err != nil {
		return nil, bad("compose.yaml is missing at the top of the plugin")
	}
	check := func(ps []Param, patternNeeded bool) error {
		for _, q := range ps {
			if !reEnv.MatchString(q.Key) {
				return bad("invalid parameter %q", q.Key)
			}
			if patternNeeded && q.Pattern == "" {
				return bad("parameter %s of an action needs a pattern", q.Key)
			}
			if _, err := regexp.Compile(q.Pattern); err != nil {
				return bad("pattern of %s: %v", q.Key, err)
			}
		}
		return nil
	}
	if err := check(pl.Params, false); err != nil {
		return nil, err
	}
	for _, a := range pl.Actions {
		if a.ID == "" || !reService.MatchString(a.Service) || len(a.Command) == 0 {
			return nil, bad("an action needs id, service and command")
		}
		if err := check(a.Params, true); err != nil {
			return nil, err
		}
	}
	return pl, nil
}

func (p *Panel) plugins() []*Plugin {
	out := []*Plugin{}
	es, _ := builtinPlugins.ReadDir("plugins")
	for _, e := range es {
		sub, _ := fs.Sub(builtinPlugins, "plugins/"+e.Name())
		if pl, err := loadPlugin(sub); err == nil {
			pl.Builtin = true
			out = append(out, pl)
		}
	}
	ds, _ := os.ReadDir(p.dir.p("plugins"))
	for _, e := range ds {
		if pl, err := loadPlugin(os.DirFS(p.dir.p("plugins", e.Name()))); err == nil && pl.ID == e.Name() {
			out = append(out, pl)
		}
	}
	return out
}

func (p *Panel) plugin(id string) (*Plugin, error) {
	for _, pl := range p.plugins() {
		if pl.ID == id {
			return pl, nil
		}
	}
	return nil, bad("plugin %q is not installed", id)
}

// addPlugin puts a plugin in the catalogue. Nothing starts until the admin
// creates an app from it, and the host-access policy applies then.
func (p *Panel) addPlugin(ctx context.Context, zipPath, repo string) (*Plugin, error) {
	tmp, err := os.MkdirTemp(p.dir.p("tmp"), "plugin-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	src := tmp + "/src"
	if repo != "" {
		if err := validRepo(repo); err != nil {
			return nil, err
		}
		var out strings.Builder
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if _, _, err := p.gitClone(ctx, &App{AppConfig: AppConfig{Repo: repo}}, src, &out); err != nil {
			return nil, bad("%v: %s", err, strings.TrimSpace(out.String()))
		}
	} else {
		if err := os.Mkdir(src, 0o700); err != nil {
			return nil, err
		}
		if err := unzipFile(zipPath, src); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	pl, err := loadPlugin(root.FS())
	if err != nil {
		return nil, err
	}
	if old, err := p.plugin(pl.ID); err == nil && old.Builtin {
		return nil, bad("%s is a built-in plugin, use another id", pl.ID)
	}
	dst := p.dir.p("plugins", pl.ID)
	if err := os.RemoveAll(dst); err != nil {
		return nil, err
	}
	return pl, os.Rename(src, dst)
}

func fillParams(ps []Param, in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, q := range ps {
		v := in[q.Key]
		if v == "" {
			v = q.Default
		}
		if v == "" && q.Generate {
			v = randToken(18)
		}
		if v == "" {
			return nil, bad("%s is required", q.Key)
		}
		if q.Pattern != "" && !regexp.MustCompile(`^(?:`+q.Pattern+`)$`).MatchString(v) {
			return nil, bad("%s has characters that are not allowed here", q.Key)
		}
		if strings.ContainsAny(v, "\x00\n\r") {
			return nil, bad("%s must be a single line", q.Key)
		}
		out[q.Key] = v
	}
	return out, nil
}

func (p *Panel) runAction(ctx context.Context, a *App, id string, in map[string]string, w io.Writer) error {
	pl, err := p.plugin(a.Plugin)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(pl.Actions, func(x PluginAction) bool { return x.ID == id })
	if i < 0 {
		return bad("unknown action")
	}
	act := pl.Actions[i]
	vals, err := fillParams(act.Params, in)
	if err != nil {
		return err
	}
	// Values travel as environment variables, never spliced into the command.
	args := []string{"exec", "-T"}
	for k, v := range vals {
		args = append(args, "-e", k+"="+v)
	}
	args = append(append(args, act.Service), act.Command...)
	if err := p.compose(ctx, a, a.Current, a.CurPort, w, args...); err != nil {
		return err
	}
	for _, q := range act.Params {
		if q.Generate && in[q.Key] == "" {
			fmt.Fprintln(w, q.Key+"="+vals[q.Key])
		}
	}
	fmt.Fprintln(w, "OK "+strconv.Quote(act.ID))
	return nil
}
