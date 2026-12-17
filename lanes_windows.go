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
