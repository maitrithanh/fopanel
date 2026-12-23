package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

const shellName, shellFlag = "cmd.exe", "/C"

func canIsolate() bool { return false }

func prepCmd(c *exec.Cmd, uid int) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	if len(c.Args) == 3 && c.Args[0] == shellName {
		// cmd.exe does its own quoting; hand it the command line untouched.
		c.SysProcAttr.CmdLine = shellName + ` /S /C "` + c.Args[2] + `"`
	}
	c.Cancel = func() error { return killTree(c, true) }
}

// Windows has no SIGTERM for detached processes, so stopping is always forced.
func killTree(c *exec.Cmd, force bool) error {
	if c.Process == nil {
		return nil
	}
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid)).Run()
}

func baseEnv() []string {
	var out []string
	for _, k := range []string{"PATH", "PATHEXT", "SystemRoot", "SystemDrive", "ComSpec", "TEMP", "TMP", "ProgramFiles", "ProgramData"} {
		if v := os.Getenv(k); v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}
