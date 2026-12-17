package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDashboardSeesAgentLanes(t *testing.T) {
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

	c := startMCP(t) // also points LOCALPLACE_HOME at a temp folder
	if got := agents(); len(got) != 1 || len(got[0].Lanes) != 0 {
		t.Fatalf("a connected agent with no lanes: %+v", got)
	}
	if text, isErr := c.tool("lane_start", map[string]any{"name": "try-a", "branch": "lane/try-a", "dir": repo, "command": `"` + self + `"`}); isErr {
		t.Fatalf("lane_start: %s", text)
	}
	c.tool("lane_run", map[string]any{"name": "try-a", "command": "exit 3"})
	c.tool("lane_note", map[string]any{"name": "try-a", "text": "first idea"})

	got := agents()
	if len(got) != 1 || len(got[0].Lanes) != 1 {
		t.Fatalf("agents: %+v", got)
	}
	l := got[0].Lanes[0]
	if l.Name != "try-a" || l.Branch != "lane/try-a" || l.Fail != 1 || l.Steps != 2 || len(l.Record) != 2 || l.Record[0]["kind"] != "note" {
		t.Fatalf("lane on the dashboard: %+v", l)
	}
	if !lanePort(l.Port) || lanePort(1) {
		t.Fatal("lanePort should know the lane's port and nothing else")
	}

	// The agent leaves: its live file goes, and the dashboard stops listing it.
	c.in.Close()
	deadline := time.Now().Add(5 * time.Second)
	for len(agents()) != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := len(agents()); n != 0 {
		t.Fatalf("%d agents still listed after disconnect", n)
	}
	if s := savingsSummary(); s == nil || s.Sessions != 1 || s.Calls < 3 {
		t.Fatalf("savings after the session: %+v", s)
	}
}
