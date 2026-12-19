package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A ready version outlives its agent session: it stays in the inbox, the
// app can start it to try, your call goes into the decisions file, and the
// next session in the project hears it.
func TestSavedVersionOutlivesSession(t *testing.T) {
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
	cmd := `"` + self + `"`

	// Session 1: a lane without a branch can't be kept; one with a branch can.
	c := startMCPHere(t)
	c.tool("lane_start", map[string]any{"name": "scratch", "dir": repo, "command": cmd})
	if text, _ := c.tool("lane_ready", map[string]any{"name": "scratch", "summary": "Just looking"}); !strings.Contains(text, "only lanes started with branch") {
		t.Fatalf("no branch: %s", text)
	}
	c.tool("lane_stop", map[string]any{"name": "scratch"})
	if text, isErr := c.tool("lane_start", map[string]any{"name": "roomy", "branch": "lane/roomy", "dir": repo, "command": cmd}); isErr {
		t.Fatalf("lane_start: %s", text)
	}
	var wt string
	for _, a := range agents() {
		for _, l := range a.Lanes {
			if l.Name == "roomy" {
				wt = l.Path
			}
		}
	}
	os.WriteFile(filepath.Join(wt, "index.html"), []byte("<h1>roomy</h1>\n"), 0o644)
	if text, _ := c.tool("lane_ready", map[string]any{"name": "roomy", "summary": "More room"}); !strings.Contains(text, "uncommitted") {
		t.Fatalf("dirty lane should be told to commit: %s", text)
	}
	c.tool("lane_commit", map[string]any{"name": "roomy", "message": "roomy"})
	if text, _ := c.tool("lane_ready", map[string]any{"name": "roomy", "summary": "Pricing gets more room", "try": "open Pricing"}); !strings.Contains(text, "stays in the inbox") {
		t.Fatalf("lane_ready: %s", text)
	}
	if len(inboxSaved(agents())) != 0 {
		t.Fatal("while the lane runs, the live card speaks for it")
	}
	c.end()

	// Session over: still in the inbox.
	saved := inboxSaved(agents())
	if len(saved) != 1 || saved[0].Name != "roomy" || saved[0].Ready.Summary != "Pricing gets more room" || saved[0].Dirty {
		t.Fatalf("saved after the session: %+v", saved)
	}
	id := saved[0].ID

	// The app starts it to try: the committed change is what runs.
	l, err := appVersions.start(id)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get("http://localhost:" + strconv.Itoa(l.Port) + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if b, _ := os.ReadFile(filepath.Join(l.workdir, "index.html")); !strings.Contains(string(b), "roomy") {
		t.Fatalf("the app's lane should run the branch: %s", b)
	}
	if s := inboxSaved(agents()); s[0].Running == nil || s[0].Running.Port != l.Port {
		t.Fatalf("running: %+v", s[0].Running)
	}
	if _, err := loadVersion("../../etc"); err == nil {
		t.Fatal("ids are checked")
	}

	// You send it back from the inbox.
	if err := decideSaved(id, false, "cards still wrap"); err != nil {
		t.Fatal(err)
	}
	if l.running() {
		t.Fatal("deciding stops the app's lane")
	}
	if len(inboxSaved(agents())) != 0 {
		t.Fatal("decided versions leave the inbox")
	}
	b, _ := os.ReadFile(filepath.Join(repo, decisionsFile))
	if !strings.Contains(string(b), "Needs work: version roomy (lane/roomy), Pricing gets more room. Why: cards still wrap") {
		t.Fatalf("decisions:\n%s", b)
	}

	// Session 2 in the project hears it once.
	c2 := startMCPHere(t)
	text, _ := c2.tool("lane_start", map[string]any{"name": "roomy", "branch": "lane/roomy", "dir": repo, "command": cmd})
	if !strings.Contains(text, "while you were away") || !strings.Contains(text, "cards still wrap") {
		t.Fatalf("next session should hear it:\n%s", text)
	}
	if text, _ := c2.tool("lanes", map[string]any{}); strings.Contains(text, "while you were away") {
		t.Fatal("told once")
	}
	if len(savedVersions()) != 0 {
		t.Fatal("told: nothing left to keep")
	}
}
