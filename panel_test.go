package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPanelTalksToAgent(t *testing.T) {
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
	if text, isErr := c.tool("lane_start", map[string]any{"name": "try-a", "branch": "lane/try-a", "dir": repo, "command": `"` + self + `"`}); isErr {
		t.Fatalf("lane_start: %s", text)
	}
	c.tool("lane_run", map[string]any{"name": "try-a", "command": "exit 0"})

	// The panel's address, as the dashboard finds it.
	var live struct{ Dash string }
	json.Unmarshal(readLive("agent")[0], &live)
	base, token, _ := strings.Cut(live.Dash, "/ws/dash?t=")
	// privvy's tabs find this lane's sidebar by its port.
	res, err := http.Get(base + "/ws/state?t=" + token)
	if err != nil {
		t.Fatal(err)
	}
	var st struct{ Tabs []wsTab }
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	for _, tab := range st.Tabs {
		if tab.Name != "try-a" {
			continue
		}
		port, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(tab.URL, "http://localhost:"), "/"))
		if got := lanePanelURL(port); got != tab.Panel || got == "" {
			t.Fatalf("panel-url %d = %q, want %q", port, got, tab.Panel)
		}
	}
	if lanePanelURL(1) != "" {
		t.Fatal("no lane on port 1")
	}
	act := func(body string, header bool) int {
		req, _ := http.NewRequest("POST", base+"/ws/panel/try-a/act?t="+token, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if header {
			req.Header.Set("X-Localplace", "1")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := act(`{"action":"note","text":"x"}`, false); code == 200 {
		t.Fatal("a post without the panel's header must be refused")
	}
	if code := act(`{"action":"note","text":"too cramped on desktop"}`, true); code != 200 {
		t.Fatalf("note: %d", code)
	}
	if code := act(`{"action":"pick"}`, true); code != 200 {
		t.Fatalf("pick: %d", code)
	}

	// The agent hears it on its next reply, once.
	text, _ := c.tool("lanes", map[string]any{})
	if !strings.Contains(text, "From the user, in the privvy workspace") || !strings.Contains(text, "too cramped on desktop") || !strings.Contains(text, "picked lane try-a") {
		t.Fatalf("next reply should carry the user's note and pick:\n%s", text)
	}
	if text, _ := c.tool("lanes", map[string]any{}); strings.Contains(text, "From the user") {
		t.Fatalf("delivered twice:\n%s", text)
	}
	if text, _ := c.tool("lane_report", map[string]any{"name": "try-a"}); !strings.Contains(text, "the user: too cramped on desktop") || !strings.Contains(text, "marked this lane: picked") {
		t.Fatalf("lane_report:\n%s", text)
	}
	if text, _ := c.tool("lanes_report", map[string]any{}); !strings.Contains(text, "picked") {
		t.Fatalf("lanes_report:\n%s", text)
	}

	// Run again: the last command runs, lands in the record, and the agent hears.
	if code := act(`{"action":"rerun"}`, true); code != 200 {
		t.Fatalf("rerun: %d", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		text, _ := c.tool("apps", map[string]any{})
		if strings.Contains(text, "ran `exit 0` again in lane try-a: passed") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("rerun never reported:\n%s", text)
		}
		time.Sleep(100 * time.Millisecond)
	}

	res, err = http.Get(base + "/ws/panel/try-a/data?t=" + token)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Verdict string
		Pass    int
		Record  []map[string]any
	}
	json.NewDecoder(res.Body).Decode(&d)
	res.Body.Close()
	if d.Verdict != "picked" || d.Pass != 1 || len(d.Record) < 4 {
		t.Fatalf("panel data: %+v", d)
	}
	if res, _ := http.Get(base + "/ws/panel/try-a/shot/1?t=" + token); res.StatusCode != 404 {
		t.Fatalf("no screenshot kept for a run step: %d", res.StatusCode)
	}
}
