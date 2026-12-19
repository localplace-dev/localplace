package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// An agent marks a version ready; the app lists it in the inbox; the
// person's "needs work" (with why) reaches the agent, leaves the inbox and
// is kept in the project's decisions for the next session.
func TestInboxReadyAndDecide(t *testing.T) {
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
	if text, isErr := c.tool("lane_start", map[string]any{"name": "roomy", "branch": "lane/roomy", "dir": repo, "command": `"` + self + `"`}); isErr {
		t.Fatalf("lane_start: %s", text)
	}
	if _, isErr := c.tool("lane_ready", map[string]any{"name": "roomy"}); !isErr {
		t.Fatal("lane_ready needs a summary")
	}
	if text, isErr := c.tool("lane_ready", map[string]any{"name": "roomy", "summary": "Pricing cards get more room on desktop", "try": "open Pricing at desktop width"}); isErr {
		t.Fatalf("lane_ready: %s", text)
	}

	find := func() *dashLane {
		for _, a := range agents() {
			for i := range a.Lanes {
				if a.Lanes[i].Name == "roomy" {
					return &a.Lanes[i]
				}
			}
		}
		return nil
	}
	l := find()
	if l == nil || l.Ready == nil || l.Ready.Summary != "Pricing cards get more room on desktop" || l.Ready.Try == "" {
		t.Fatalf("inbox entry: %+v", l)
	}
	if err := laneAct(l.Port, "merge", "", false); err == nil {
		t.Fatal("only pick and needs-work")
	}
	if err := laneAct(l.Port, "needs-work", "cards still wrap at 1280px", true); err != nil {
		t.Fatal(err)
	}
	if l = find(); l.Ready != nil || l.Verdict != "needs work" {
		t.Fatalf("after deciding: ready=%v verdict=%q", l.Ready, l.Verdict)
	}
	b, _ := os.ReadFile(filepath.Join(repo, decisionsFile))
	got := string(b)
	for _, want := range []string{"Needs work: version roomy (lane/roomy)", "Pricing cards get more room on desktop", "Why: cards still wrap at 1280px"} {
		if !strings.Contains(got, want) {
			t.Fatalf("decisions file lacks %q:\n%s", want, got)
		}
	}
	if d := inboxDecisions([]string{repo}); len(d) != 1 || !strings.Contains(d[0].Lines[0], "Needs work") {
		t.Fatalf("app's Decided list: %+v", d)
	}
	// The agent hears it on its next reply.
	text, _ := c.tool("lanes", map[string]any{})
	if !strings.Contains(text, "cards still wrap at 1280px") {
		t.Fatalf("agent didn't get the reason:\n%s", text)
	}
	// Ready again after more work: back in the inbox.
	c.tool("lane_ready", map[string]any{"name": "roomy", "summary": "Cards no longer wrap"})
	if l = find(); l.Ready == nil || l.Ready.Summary != "Cards no longer wrap" {
		t.Fatalf("ready again: %+v", l.Ready)
	}
}
