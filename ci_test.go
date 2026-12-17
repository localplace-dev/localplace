package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLaneCI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a shell script")
	}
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
	head, _ := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	sha := strings.TrimSpace(string(head))

	// A stand-in gh that answers `gh run list` for this commit.
	bin := t.TempDir()
	script := "#!/bin/sh\ncat <<'J'\n[{\"name\":\"tests\",\"status\":\"completed\",\"conclusion\":\"failure\",\"headSha\":\"" + sha + "\",\"url\":\"https://example.com/1\"}," +
		"{\"name\":\"build\",\"status\":\"in_progress\",\"conclusion\":\"\",\"headSha\":\"" + sha + "\",\"url\":\"https://example.com/2\"}]\nJ\n"
	os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	c.tool("lane_start", map[string]any{"name": "ci", "branch": "lane/ci", "dir": repo, "command": `"` + self + `"`})
	text, isErr := c.tool("lane_ci", map[string]any{"name": "ci"})
	if isErr || !strings.Contains(text, "failure") || !strings.Contains(text, "1 still running") {
		t.Fatalf("lane_ci:\n%s", text)
	}
	if text, _ := c.tool("lane_report", map[string]any{"name": "ci"}); !strings.Contains(text, "FAIL ci") {
		t.Fatalf("finished checks belong in the record:\n%s", text)
	}
}
