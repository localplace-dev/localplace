package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAskToPick(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>v1</h1>\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	if _, err := newAsk(repo, "  "); err == nil {
		t.Fatal("an empty ask is refused")
	}
	if _, err := newAsk(filepath.Join(repo, "nope"), "x"); err == nil {
		t.Fatal("the project must exist")
	}
	a, err := newAsk(filepath.Join(repo), "Make checkout feel faster on phones")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadAsk("../" + a.ID); err == nil {
		t.Fatal("ids are checked")
	}

	c := startMCPHere(t)
	text, _ := c.tool("lane_start", map[string]any{"name": "fast", "branch": "lane/fast", "dir": repo, "command": `"` + self + `"`})
	if !strings.Contains(text, "New asks from the user") || !strings.Contains(text, a.ID) || !strings.Contains(text, "checkout feel faster") {
		t.Fatalf("the session should hear the ask:\n%s", text)
	}
	if text, _ := c.tool("lanes", map[string]any{}); strings.Contains(text, "New asks") {
		t.Fatal("heard once")
	}
	if text, _ := c.tool("asks", map[string]any{}); !strings.Contains(text, a.ID) || !strings.Contains(text, "open") {
		t.Fatalf("asks: %s", text)
	}
	if _, isErr := c.tool("ask_take", map[string]any{"id": a.ID}); !isErr {
		t.Fatal("ask_take needs a plan")
	}
	if text, isErr := c.tool("ask_take", map[string]any{"id": a.ID, "plan": "One-page checkout, and a version that keeps steps but loads faster"}); isErr {
		t.Fatal(text)
	}
	if text, isErr := c.tool("lane_ready", map[string]any{"name": "fast", "summary": "Checkout on one page", "ask": a.ID}); isErr {
		t.Fatal(text)
	}
	asks, projects := inboxAsks(agents(), nil)
	if len(asks) != 1 || asks[0].Status != "taken" || asks[0].Plan == "" || len(asks[0].Versions) != 1 || asks[0].Versions[0] != "fast" {
		t.Fatalf("app's asked list: %+v", asks)
	}
	found := false
	for _, p := range projects {
		if p.Root == filepath.Clean(asks[0].Root) {
			found = p.Agent
		}
	}
	if !found {
		t.Fatalf("project with a working agent: %+v", projects)
	}

	var port int
	for _, ag := range agents() {
		for _, l := range ag.Lanes {
			if l.Name == "fast" {
				port = l.Port
			}
		}
	}
	if err := laneAct(port, "pick", "fast enough", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := loadAsk(a.ID); got.Status != "done" || got.Picked != "fast" {
		t.Fatalf("a pick finishes the ask: %+v", got)
	}
	if text, _ := c.tool("asks", map[string]any{}); strings.Contains(text, a.ID) {
		t.Fatal("done asks aren't listed for agents")
	}
}
