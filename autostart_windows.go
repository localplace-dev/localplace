package main

import (
	"os"
	"os/exec"
	"syscall"
)

// Start at login on Windows: the current user's Run key in the registry.

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func loginSupported() bool { return true }

func regCmd(args ...string) *exec.Cmd {
	c := exec.Command("reg", args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}

func startAtLogin() bool {
	return regCmd("query", runKey, "/v", "localplace").Run() == nil
}

func setStartAtLogin(on bool) error {
	if !on {
		if startAtLogin() {
			return regCmd("delete", runKey, "/v", "localplace", "/f").Run()
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return regCmd("add", runKey, "/v", "localplace", "/t", "REG_SZ", "/d", `"`+exe+`" app --background`, "/f").Run()
}
