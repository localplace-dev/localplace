package main

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

// shellCommand runs command through cmd.exe exactly as written. Go's usual
// argument quoting (backslash-escaped quotes) isn't understood by cmd, so
// the command line is passed raw; /S strips only the outer quotes.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	c := exec.CommandContext(ctx, "cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /S /C "` + command + `"`}
	return c
}

func setProcessGroup(c *exec.Cmd) {}

// killTree stops the lane and every process it started.
func killTree(c *exec.Cmd) {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid)).Run()
}

// pidAlive reports whether a process is still running.
func pidAlive(pid int) bool {
	h, err := syscall.OpenProcess(0x1000 /* PROCESS_QUERY_LIMITED_INFORMATION */, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}

// killGroup stops a lane and every process it started, by its pid.
func killGroup(pid int) {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}
