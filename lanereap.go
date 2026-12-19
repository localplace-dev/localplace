package main

// Leftover lanes. A lane's dev server and checkout belong to the session
// that started it, and go when it ends. But an agent may kill localplace's
// tool server outright, before it can clean up. So each running lane leaves
// a small note (who owns it, its process, its checkout), and the localplace
// app stops lanes whose owner is gone: their dev servers, and their
// checkouts unless they hold uncommitted work. Branches are never touched.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type laneProc struct {
	Owner    int    `json:"owner"` // the localplace process that started it
	PID      int    `json:"pid"`   // the dev server's process (group leader)
	Name     string `json:"name"`
	Repo     string `json:"repo,omitempty"`
	Worktree string `json:"worktree,omitempty"`
}

func laneProcsDir() string { return filepath.Join(configDir(), "lane-procs") }

func (l *lane) procNote() string {
	if l.cmd == nil || l.cmd.Process == nil {
		return ""
	}
	return filepath.Join(laneProcsDir(), fmt.Sprintf("%d-%d.json", os.Getpid(), l.cmd.Process.Pid))
}

func (l *lane) writeProcNote() {
	p := l.procNote()
	if p == "" {
		return
	}
	b, _ := json.Marshal(laneProc{Owner: os.Getpid(), PID: l.cmd.Process.Pid, Name: l.Name, Repo: l.repo, Worktree: l.worktree})
	os.MkdirAll(laneProcsDir(), 0o700)
	os.WriteFile(p, b, 0o600)
}

func (l *lane) dropProcNote() {
	if p := l.procNote(); p != "" {
		os.Remove(p)
	}
}

// reapLanes stops lanes whose owner has gone. It returns how many.
func reapLanes() int {
	files, _ := filepath.Glob(filepath.Join(laneProcsDir(), "*.json"))
	n := 0
	for _, f := range files {
		var p laneProc
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &p) != nil || p.Owner <= 0 || p.PID <= 0 {
			os.Remove(f)
			continue
		}
		if pidAlive(p.Owner) {
			continue
		}
		if pidAlive(p.PID) {
			killGroup(p.PID)
		}
		if p.Worktree != "" && p.Repo != "" && strings.Contains(p.Worktree, "localplace-lanes") {
			if out, err := git(p.Worktree, "status", "--porcelain"); err == nil && out == "" {
				git(p.Repo, "worktree", "remove", "--force", p.Worktree)
				os.RemoveAll(p.Worktree)
				git(p.Repo, "worktree", "prune")
			}
		}
		os.Remove(f)
		n++
	}
	return n
}
