//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func appCommand(command string) *exec.Cmd {
	c := shellCommand(context.Background(), command)
	setProcessGroup(c)
	return c
}

func endProc(pid int, force bool) {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	syscall.Kill(pid, sig)
}

// procStart is when a process started, as ps prints it.
func procStart(pid int) string {
	out, err := psOut("-o", "lstart=", "-p", strconv.Itoa(pid))
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(out), " ")
}

func psOut(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "ps", args...)
	c.Env = append(os.Environ(), "LC_ALL=C") // the date in one known form
	b, err := c.Output()
	return string(b), err
}

// devPath is the PATH your terminal has. An app opened from the Dock gets a
// bare one, without Homebrew, nvm and the like.
var devPath = sync.OnceValue(func() string {
	sh := os.Getenv("SHELL")
	if sh == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, sh, "-i", "-l", "-c", `printf '\n__LP__%s__LP__' "$PATH"`)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no terminal to grab
	c.WaitDelay = time.Second
	out, _ := c.Output()
	if p := strings.Split(string(out), "__LP__"); len(p) >= 3 && strings.Contains(p[1], "/") {
		return p[1]
	}
	return ""
})

// scanListeners is what's listening on this computer, for this user, with
// each program's folder. Empty where lsof isn't installed.
func scanListeners() ([]listener, map[int]*proc) {
	all := map[int]*proc{}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpn").Output()
	ls := parseListeners(string(out))
	if len(ls) == 0 {
		return nil, all
	}
	ps, err := psOut("-axo", "pid=,ppid=,pgid=,lstart=,command=")
	if err != nil {
		return nil, all
	}
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 9 {
			continue
		}
		p := &proc{start: strings.Join(f[3:8], " ")}
		p.pid, _ = strconv.Atoi(f[0])
		p.ppid, _ = strconv.Atoi(f[1])
		p.pgid, _ = strconv.Atoi(f[2])
		// The command as written, inner spaces kept: it follows the year.
		if i := strings.Index(line, " "+f[7]+" "); i >= 0 {
			p.cmd = strings.TrimSpace(line[i+len(f[7])+2:])
		}
		all[p.pid] = p
	}
	// Folders, for the listeners and what started them.
	want := map[int]bool{}
	for _, l := range ls {
		for p := all[l.pid]; p != nil && !want[p.pid]; p = all[p.ppid] {
			if p.pid <= 1 {
				break
			}
			want[p.pid] = true
		}
	}
	ids := make([]string, 0, len(want))
	for pid := range want {
		ids = append(ids, strconv.Itoa(pid))
	}
	out, _ = exec.CommandContext(ctx, "lsof", "-nP", "-a", "-p", strings.Join(ids, ","), "-d", "cwd", "-Fpn").Output()
	pid := 0
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n/") && all[pid] != nil:
			all[pid].cwd = line[1:]
		}
	}
	return ls, all
}

// parseListeners reads lsof -Fpn: p<pid>, then n<address> for each socket.
func parseListeners(out string) []listener {
	var ls []listener
	at := map[[2]int]int{}
	pid := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "p") {
			pid, _ = strconv.Atoi(line[1:])
		}
		i := strings.LastIndex(line, ":")
		if !strings.HasPrefix(line, "n") || i < 0 {
			continue
		}
		port, err := strconv.Atoi(line[i+1:])
		if err != nil {
			continue
		}
		host := line[1:i]
		open := !strings.HasPrefix(host, "127.") && host != "[::1]" && host != "localhost"
		k := [2]int{pid, port}
		if j, ok := at[k]; ok { // IPv4 and IPv6
			ls[j].open = ls[j].open || open
			continue
		}
		at[k] = len(ls)
		ls = append(ls, listener{pid, port, open})
	}
	return ls
}
