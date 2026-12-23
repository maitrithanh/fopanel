//go:build unix

package main

import (
	"os"
	"os/exec"
	"syscall"
)

const shellName, shellFlag = "/bin/sh", "-c"

// canIsolate: only root can start each app under its own user.
func canIsolate() bool { return os.Geteuid() == 0 }

func prepCmd(c *exec.Cmd, uid int) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if uid > 0 && canIsolate() {
		c.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(uid)}
	}
	// On cancel, take the whole process group, not only the shell.
	c.Cancel = func() error { return killTree(c, true) }
}

func killTree(c *exec.Cmd, force bool) error {
	if c.Process == nil {
		return nil
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(-c.Process.Pid, sig)
}

func baseEnv() []string {
	return []string{"PATH=" + envOr("PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"),
		"LANG=" + envOr("LANG", "C.UTF-8")}
}
