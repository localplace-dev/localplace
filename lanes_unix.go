//go:build !windows

package main

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func shellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", command)
}

// setProcessGroup puts the lane in its own process group, so stopping it
// also stops whatever its dev server started (watchers, bundlers).
func setProcessGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killTree asks the lane's whole process group to stop, then forces it.
func killTree(c *exec.Cmd) {
	pg := -c.Process.Pid
	syscall.Kill(pg, syscall.SIGTERM)
	time.AfterFunc(3*time.Second, func() { syscall.Kill(pg, syscall.SIGKILL) })
}

// pidAlive reports whether a process is still running.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// killGroup stops a lane's process group by its leader's pid.
func killGroup(pid int) {
	syscall.Kill(-pid, syscall.SIGTERM)
	time.AfterFunc(3*time.Second, func() { syscall.Kill(-pid, syscall.SIGKILL) })
}
