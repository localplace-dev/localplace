package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLaneWatch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "status.txt"), []byte("ok\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	c.tool("lane_start", map[string]any{"name": "w", "branch": "lane/w", "dir": repo, "command": `"` + self + `"`})
	test := "grep -q ok status.txt"
	if runtime.GOOS == "windows" {
		test = "findstr ok status.txt"
	}
	if text, isErr := c.tool("lane_watch", map[string]any{"name": "w", "command": test}); isErr {
		t.Fatalf("lane_watch: %s", text)
	}
	wt := filepath.Join(os.TempDir(), "localplace-lanes", laneFolder(repoRoot(repo), "w"))
	waitFor := func(want string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if text, _ := c.tool("lanes", map[string]any{}); strings.Contains(text, want) {
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Fatalf("never heard %q", want)
	}
	time.Sleep(1200 * time.Millisecond)
	os.WriteFile(filepath.Join(wt, "status.txt"), []byte("bad\n"), 0o644)
	waitFor("started FAILING after the latest change")
	os.WriteFile(filepath.Join(wt, "status.txt"), []byte("ok again\n"), 0o644)
	waitFor("passes again")
	if text, _ := c.tool("lane_report", map[string]any{"name": "w"}); !strings.Contains(text, "ok   run") {
		t.Fatalf("watch runs belong in the record:\n%s", text)
	}
	if text, _ := c.tool("lane_watch", map[string]any{"name": "w", "stop": true}); !strings.Contains(text, "Stopped") {
		t.Fatal(text)
	}
}
