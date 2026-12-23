package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// All access below goes through os.Root: a symlink planted by an app cannot
// lead the panel outside that app's folder.

const (
	maxUnpacked = 4 << 30
	maxEntries  = 300000
	keepBackups = 7
)

func chownTree(dir string, uid int) error {
	if uid <= 0 || !canIsolate() {
		return nil
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	return fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return r.Lchown(filepath.FromSlash(p), uid, uid)
	})
}

func unzipFile(archive, dir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return bad("not a valid zip file")
	}
	defer zr.Close()
	if len(zr.File) > maxEntries {
		return bad("too many files in the zip")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	// GitHub-style archives wrap everything in one folder; unwrap it.
	prefix := ""
	for i, f := range zr.File {
		if strings.HasPrefix(f.Name, "__MACOSX/") {
			continue
		}
		top, _, nested := strings.Cut(f.Name, "/")
		if !nested || (prefix != "" && prefix != top+"/") {
			prefix = ""
			break
		}
		if i == 0 || prefix == "" {
			prefix = top + "/"
		}
	}
	var left int64 = maxUnpacked
	for _, f := range zr.File {
		name := strings.TrimPrefix(f.Name, prefix)
		if name == "" || strings.HasPrefix(f.Name, "__MACOSX/") {
			continue
		}
		local := filepath.FromSlash(strings.TrimSuffix(name, "/"))
		if !filepath.IsLocal(local) || !filepath.IsLocal(filepath.FromSlash(f.Name)) || strings.Contains(name, `\`) {
			return bad("unsafe path in zip: %q", f.Name)
		}
		mode := f.Mode()
		if mode.IsDir() {
			if err := root.MkdirAll(local, 0o755); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() {
			continue // symlinks and devices have no place in an upload
		}
		if err := root.MkdirAll(filepath.Dir(local), 0o755); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := root.OpenFile(local, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644|mode.Perm()&0o111)
		if err != nil {
			src.Close()
			return err
		}
		n, err := io.Copy(dst, io.LimitReader(src, left+1))
		src.Close()
		if e := dst.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if left -= n; left < 0 {
			return bad("the zip unpacks to more than 4 GB")
		}
	}
	return nil
}

// ---- file manager ----

type fileInfo struct {
	Name string    `json:"name"`
	Dir  bool      `json:"dir"`
	Link bool      `json:"link"`
	Size int64     `json:"size"`
	At   time.Time `json:"at"`
}

func (p *Panel) appRoot(name string) (*os.Root, *App, error) {
	a, ok := p.st.app(name)
	if !ok {
		return nil, nil, errNoApp
	}
	if err := p.makeAppDirs(a); err != nil {
		return nil, nil, err
	}
	r, err := os.OpenRoot(p.dir.app(name))
	return r, a, err
}

func cleanPath(s string) (string, error) {
	s = strings.Trim(path.Clean("/"+s), "/")
	if s == "" {
		return ".", nil
	}
	l := filepath.FromSlash(s)
	if !filepath.IsLocal(l) {
		return "", bad("invalid path")
	}
	return l, nil
}

func listDir(r *os.Root, dir string) ([]fileInfo, error) {
	f, err := r.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	es, err := f.ReadDir(5000)
	if err != nil && err != io.EOF {
		return nil, err
	}
	out := []fileInfo{}
	for _, e := range es {
		i, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, fileInfo{e.Name(), e.IsDir(), i.Mode()&fs.ModeSymlink != 0, i.Size(), i.ModTime()})
	}
	slices.SortFunc(out, func(a, b fileInfo) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (p *Panel) saveFile(r *os.Root, a *App, name string, src io.Reader) error {
	_, statErr := r.Lstat(name)
	f, err := r.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, src)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && statErr != nil { // new file: hand it to the app's user
		err = ownPath(r, a, name)
	}
	return err
}

func ownPath(r *os.Root, a *App, name string) error {
	if !canIsolate() || a.Kind == "compose" || a.UID <= 0 {
		return nil
	}
	return r.Lchown(name, a.UID, a.UID)
}

// ---- backups ----

var reBackup = regexp.MustCompile(`^\d{8}-\d{6}\.tar\.gz$`)

// backup archives the app's data folder. The app pauses while files are
// copied, which is what makes a database copy consistent.
func (p *Panel) backup(name string) (string, error) {
	mu := p.lockFor(name)
	mu.Lock()
	defer mu.Unlock()
	a, ok := p.st.app(name)
	if !ok {
		return "", errNoApp
	}
	if err := p.makeAppDirs(a); err != nil {
		return "", err
	}
	if err := os.MkdirAll(p.dir.p("backups", name), 0o700); err != nil {
		return "", err
	}
	file := time.Now().Format("20060102-150405") + ".tar.gz"
	dst := p.dir.p("backups", name, file)
	err := p.paused(a, func() error { return tarDir(p.dir.data(name), dst+".part") })
	if err != nil {
		os.Remove(dst + ".part")
		if errors.Is(err, fs.ErrPermission) && !canIsolate() {
			return "", bad("the container owns some of these files; backing them up needs the panel to run as root (sudo fopanel install)")
		}
		return "", err
	}
	if err := os.Rename(dst+".part", dst); err != nil {
		return "", err
	}
	bs := p.backups(name)
	for i, b := range bs { // newest first
		if i >= keepBackups {
			os.Remove(p.dir.p("backups", name, b.Name))
		}
	}
	return file, nil
}

// paused stops a running app around fn and always starts it again.
func (p *Panel) paused(a *App, fn func() error) error {
	live := !a.Stopped && a.Current != "" && a.Kind != "static" && a.Kind != "proxy"
	if live {
		if err := p.halt(a); err != nil {
			return errors.Join(err, p.start(a.Name))
		}
	}
	err := fn()
	if live {
		err = errors.Join(err, p.start(a.Name))
	}
	return err
}

func (p *Panel) backups(name string) []fileInfo {
	out := []fileInfo{}
	es, _ := os.ReadDir(p.dir.p("backups", name))
	for _, e := range slices.Backward(es) {
		if i, err := e.Info(); err == nil && reBackup.MatchString(e.Name()) {
			out = append(out, fileInfo{Name: e.Name(), Size: i.Size(), At: i.ModTime()})
		}
	}
	return out
}

func (p *Panel) restore(name, file string) error {
	if !reBackup.MatchString(file) {
		return bad("unknown backup")
	}
	mu := p.lockFor(name)
	if !mu.TryLock() {
		return errBusy
	}
	defer mu.Unlock()
	a, ok := p.st.app(name)
	if !ok {
		return errNoApp
	}
	src := p.dir.p("backups", name, file)
	if _, err := os.Stat(src); err != nil {
		return bad("unknown backup")
	}
	if err := p.makeAppDirs(a); err != nil {
		return err
	}
	data := p.dir.data(name)
	old, fresh := data+".old", data+".new"
	return p.paused(a, func() error {
		// Unpack beside the live data first: a broken archive changes nothing.
		if err := os.RemoveAll(fresh); err != nil {
			return err
		}
		if err := os.Mkdir(fresh, 0o700); err != nil {
			return err
		}
		if err := untar(src, fresh, a); err != nil {
			os.RemoveAll(fresh)
			return err
		}
		if err := os.RemoveAll(old); err != nil {
			return err
		}
		if err := os.Rename(data, old); err != nil {
			return err
		}
		if err := os.Rename(fresh, data); err != nil {
			return errors.Join(err, os.Rename(old, data))
		}
		if err := os.RemoveAll(old); err != nil {
			p.appLog(name, "restored, but the previous data could not be removed: "+err.Error())
		}
		return nil
	})
}

func tarDir(dir, dst string) (err error) {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		local := filepath.FromSlash(name)
		fi, err := root.Lstat(local)
		if err != nil {
			return err
		}
		link := ""
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			if link, err = root.Readlink(local); err != nil {
				return err
			}
		case !fi.IsDir() && !fi.Mode().IsRegular():
			return nil // sockets and pipes are recreated by the app
		}
		h, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return err
		}
		h.Name = name
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		src, err := root.Open(local)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.CopyN(tw, src, h.Size)
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Sync()
}

func untar(src, dir string, a *App) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	type dirMode struct {
		name string
		mode fs.FileMode
	}
	var dirModes []dirMode
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(path.Clean(h.Name))
		if !filepath.IsLocal(name) {
			return bad("unsafe path in backup: %q", h.Name)
		}
		mode := fs.FileMode(h.Mode) & 0o777
		switch h.Typeflag {
		case tar.TypeDir:
			if name != "." {
				if err := root.Mkdir(name, 0o700); err != nil {
					return err
				}
			}
			dirModes = append(dirModes, dirMode{name, mode})
		case tar.TypeSymlink:
			if err := root.Symlink(h.Linkname, name); err != nil {
				return err
			}
		case tar.TypeReg:
			w, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, tr)
			if e := w.Close(); err == nil {
				err = e
			}
			if err != nil {
				return err
			}
			if err := root.Chmod(name, mode); err != nil {
				return err
			}
		default:
			continue
		}
		if canIsolate() {
			uid, gid := h.Uid, h.Gid // containers: keep the original owners
			if a.Kind != "compose" {
				uid, gid = a.UID, a.UID
			}
			if err := root.Lchown(name, uid, gid); err != nil {
				return err
			}
		}
	}
	if runtime.GOOS != "windows" {
		for _, d := range slices.Backward(dirModes) {
			if err := root.Chmod(d.name, d.mode); err != nil {
				return err
			}
		}
	}
	return nil
}
