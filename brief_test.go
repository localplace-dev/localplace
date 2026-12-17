package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrief(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>v1</h1>\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	if text, isErr := c.tool("decide", map[string]any{"text": "Ship the grid only at 900px and up: phones stay one column.", "dir": repo}); isErr {
		t.Fatalf("decide: %s", text)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, decisionsFile)); !strings.Contains(string(b), "phones stay one column") {
		t.Fatalf("decisions file: %q", b)
	}
	c.tool("lane_start", map[string]any{"name": "grid", "branch": "lane/grid", "dir": repo, "command": `"` + self + `"`})
	c.tool("lane_run", map[string]any{"name": "grid", "command": "exit 2"})
	c.tool("lane_note", map[string]any{"name": "grid", "text": "try 1: fixed width breaks phones"})

	text, _ := c.tool("brief", map[string]any{})
	for _, want := range []string{"Decisions", "phones stay one column", "grid (branch lane/grid): 0 passing, 1 failing", "FAIL run", "agent: try 1: fixed width breaks phones"} {
		if !strings.Contains(text, want) {
			t.Fatalf("brief is missing %q:\n%s", want, text)
		}
	}
	if n := len(text) / 4; n > 2500 {
		t.Fatalf("brief should be short: ~%d tokens", n)
	}
}
