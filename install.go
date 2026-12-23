package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const unitPath = "/etc/systemd/system/fopanel.service"
const plistPath = "/Library/LaunchDaemons/io.fopanel.plist"

// The panel runs as root so it can give every app its own user. The unit takes
// away what it does not need: the system is read-only outside the data folder
// and no process, panel or app, can gain new privileges.
const unit = `[Unit]
Description=fopanel
After=network-online.target docker.service
Wants=network-online.target

[Service]
ExecStart=%s
Environment=DOCKER_CONFIG=%s
Restart=always
RestartSec=2
TimeoutStopSec=30
LimitNOFILE=65536
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=%s
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
LockPersonality=yes
CapabilityBoundingSet=CAP_NET_BIND_SERVICE CAP_SETUID CAP_SETGID CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_KILL

[Install]
WantedBy=multi-user.target
`

const plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>io.fopanel</string>
<key>ProgramArguments</key><array>%s</array>
<key>EnvironmentVariables</key><dict><key>PATH</key><string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string></dict>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
<key>StandardErrorPath</key><string>/var/log/fopanel.log</string>
</dict></plist>
`

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func install(o options) error {
	bin := "/usr/local/bin/fopanel"
	if runtime.GOOS == "windows" {
		bin = filepath.Join(os.Getenv("ProgramFiles"), "fopanel", "fopanel.exe")
	} else if os.Geteuid() != 0 {
		return errors.New("run this with sudo")
	}
	for _, s := range []string{o.data, o.listen, o.http, o.https, o.acmeURL} {
		if strings.ContainsAny(s, "\"'<>&%$\n\\") && runtime.GOOS != "windows" {
			return fmt.Errorf("unsupported character in %q", s)
		}
	}
	// Stop a running copy first; Windows cannot replace a program in use.
	stopService()
	if err := copySelf(bin); err != nil {
		return err
	}
	args := []string{bin, "serve", "-data=" + o.data, "-listen=" + o.listen, "-http=" + o.http, "-https=" + o.https}
	if o.acmeURL != "" {
		args = append(args, "-acme-url="+o.acmeURL)
	}
	d := dirs{o.data}
	if err := d.init(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// Only administrators and the system may read the panel's data.
		if err := run("icacls", o.data, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"); err != nil {
			return err
		}
	}
	if _, err := os.Stat(d.p("state.json")); errors.Is(err, os.ErrNotExist) {
		if err := requestReset(o, false); err != nil {
			return err
		}
	}
	if err := startService(o, args); err != nil {
		return err
	}
	c, err := selfSigned(d.p("certs", "_panel.pem"))
	if err != nil {
		return err
	}
	_, port, _ := strings.Cut(o.listen[strings.LastIndex(o.listen, ":"):], ":")
	fmt.Printf("fopanel is running. Open https://<this machine>:%s\n", port)
	fmt.Println("The browser warns about the certificate until you set a panel domain. It should show SHA-256:")
	fmt.Println(fingerprint(c))
	return nil
}

func startService(o options, args []string) error {
	switch runtime.GOOS {
	case "linux":
		if _, err := os.Stat("/run/systemd/system"); err != nil {
			return fmt.Errorf("no systemd here; have your init system run: %s", strings.Join(args, " "))
		}
		quoted := make([]string, len(args))
		for i, a := range args {
			quoted[i] = `"` + a + `"`
		}
		text := fmt.Sprintf(unit, strings.Join(quoted, " "), filepath.Join(o.data, "docker"), o.data)
		if err := os.WriteFile(unitPath, []byte(text), 0o644); err != nil {
			return err
		}
		if err := run("systemctl", "daemon-reload"); err != nil {
			return err
		}
		return run("systemctl", "enable", "--now", "fopanel")
	case "darwin":
		var b strings.Builder
		for _, a := range args {
			b.WriteString("<string>" + a + "</string>")
		}
		if err := os.WriteFile(plistPath, []byte(fmt.Sprintf(plist, b.String())), 0o644); err != nil {
			return err
		}
		return run("launchctl", "bootstrap", "system", plistPath)
	case "windows":
		q := make([]string, len(args))
		for i, a := range args {
			q[i] = `"` + a + `"`
		}
		if err := run("schtasks", "/Create", "/F", "/TN", "fopanel", "/SC", "ONSTART", "/RU", "SYSTEM", "/RL", "HIGHEST", "/TR", strings.Join(q, " ")); err != nil {
			return err
		}
		return run("schtasks", "/Run", "/TN", "fopanel")
	}
	return fmt.Errorf("no service support on %s; run: %s", runtime.GOOS, strings.Join(args, " "))
}

func stopService() {
	switch runtime.GOOS {
	case "linux":
		run("systemctl", "stop", "fopanel")
	case "darwin":
		run("launchctl", "bootout", "system/io.fopanel")
	case "windows":
		run("schtasks", "/End", "/TN", "fopanel")
	}
}

func uninstallService() error {
	stopService()
	var err error
	switch runtime.GOOS {
	case "linux":
		run("systemctl", "disable", "fopanel")
		err = os.Remove(unitPath)
		run("systemctl", "daemon-reload")
	case "darwin":
		err = os.Remove(plistPath)
	case "windows":
		err = run("schtasks", "/Delete", "/F", "/TN", "fopanel")
	}
	if err == nil {
		fmt.Println("Service removed. Apps, backups and settings are still in the data folder.")
	}
	return err
}

func copySelf(dst string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	if self == dst {
		return nil
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	os.Remove(dst + ".new")
	out, err := os.OpenFile(dst+".new", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(dst+".new", dst)
}
