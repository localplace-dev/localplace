package main

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

func appCommand(command string) *exec.Cmd {
	c := shellCommand(context.Background(), command)
	c.SysProcAttr.HideWindow = true
	return c
}

func endProc(pid int, force bool) {
	exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid)).Run()
}

// procStart is when a process started, which tells a reused pid apart.
func procStart(pid int) string {
	h, err := syscall.OpenProcess(0x1000 /* PROCESS_QUERY_LIMITED_INFORMATION */, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	var made, ended, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &made, &ended, &kernel, &user) != nil {
		return ""
	}
	return strconv.FormatInt(made.Nanoseconds(), 10)
}

func devPath() string { return "" } // apps get the same PATH as everything else

// scanListeners: Windows doesn't say which folder another program runs in,
// so only apps you've added are listed there.
func scanListeners() ([]listener, map[int]*proc) { return nil, map[int]*proc{} }
