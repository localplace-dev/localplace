package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A lane whose owner died is stopped by the app: dev server and checkout.
func TestReapLanes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	wt := filepath.Join(t.TempDir(), "localplace-lanes", "x-orphan")
	run(t, repo, "git", "worktree", "add", "-q", "-b", "lane/orphan", wt)

	dead := exec.Command("true")
	dead.Run()
	server := exec.Command("sleep", "30")
	setProcessGroup(server)
	server.Start()
	exited := make(chan struct{})
	go func() { server.Wait(); close(exited) }()

	write := func(owner int) string {
		os.MkdirAll(laneProcsDir(), 0o700)
		b, _ := json.Marshal(laneProc{Owner: owner, PID: server.Process.Pid, Name: "orphan", Repo: repo, Worktree: wt})
		f := filepath.Join(laneProcsDir(), "n.json")
		os.WriteFile(f, b, 0o600)
		return f
	}
	write(os.Getpid())
	if reapLanes() != 0 {
		t.Fatal("a live owner's lane is left alone")
	}
	f := write(dead.Process.Pid)
	if reapLanes() != 1 {
		t.Fatal("should reap")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("dev server still running")
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatal("clean checkout should be removed")
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("note should be gone")
	}
	if _, err := git(repo, "rev-parse", "--verify", "refs/heads/lane/orphan"); err != nil {
		t.Fatal("the branch stays")
	}
}
