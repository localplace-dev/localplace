package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Know it works before you merge: the All lanes tab compares every lane and
// merges (or opens a pull request for) the one the person picks.
func TestCompareAndMerge(t *testing.T) {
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
	for _, n := range []string{"a", "b"} {
		if text, isErr := c.tool("lane_start", map[string]any{"name": n, "branch": "lane/" + n, "dir": repo, "command": `"` + self + `"`}); isErr {
			t.Fatalf("lane_start %s: %s", n, text)
		}
	}
	// Both lanes change the same line, differently, and run the same test.
	runA := writeH1("A") + " && exit 0"
	c.tool("lane_run", map[string]any{"name": "a", "command": runA})
	c.tool("lane_run", map[string]any{"name": "b", "command": writeH1("B") + " && exit 1"})

	var live struct{ Dash string }
	json.Unmarshal(readLive("agent")[0], &live)
	base, token, _ := strings.Cut(live.Dash, "/ws/dash?t=")
	get := func(path string) (int, string) {
		res, err := http.Get(base + path + "?t=" + token)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	post := func(body string, header bool) (int, map[string]string) {
		req, _ := http.NewRequest("POST", base+"/ws/compare/act?t="+token, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if header {
			req.Header.Set("X-Localplace", "1")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]string
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	type lane struct {
		Lane, Why, Target, Merged string
		CanMerge, CanPR           bool
		Ahead, Pass, Fail         int
		Tests                     map[string]struct{ OK bool }
	}
	data := func() map[string]lane {
		code, body := get("/ws/compare/data")
		if code != 200 {
			t.Fatalf("compare data: %d %s", code, body)
		}
		var d struct{ Lanes []lane }
		json.Unmarshal([]byte(body), &d)
		m := map[string]lane{}
		for _, l := range d.Lanes {
			m[l.Lane] = l
		}
		return m
	}

	// The tab comes first, and the pages load.
	_, st := get("/ws/state")
	var state struct {
		Tabs []struct{ Name, URL, Panel string }
	}
	json.Unmarshal([]byte(st), &state)
	if len(state.Tabs) != 3 || state.Tabs[0].Name != compareTab || state.Tabs[0].Panel == "" {
		t.Fatalf("All lanes should be the first tab: %s", st)
	}
	for _, p := range []string{"/ws/compare", "/ws/compare/merge", "/ws/compare.js", "/ws/compare.css"} {
		if code, _ := get(p); code != 200 {
			t.Fatalf("%s: %d", p, code)
		}
	}

	// Same test, side by side; uncommitted work can't be merged.
	d := data()
	if !d["a"].Tests["run "+runA].OK && d["a"].Pass != 1 {
		t.Fatalf("lane a's test: %+v", d["a"])
	}
	if d["b"].Fail != 1 {
		t.Fatalf("lane b should show its failing test: %+v", d["b"])
	}
	if d["a"].CanMerge || !strings.Contains(d["a"].Why, "committed") {
		t.Fatalf("uncommitted lane must not be mergeable: %+v", d["a"])
	}

	c.tool("lane_commit", map[string]any{"name": "a", "message": "A heading", "report": true})
	c.tool("lane_commit", map[string]any{"name": "b", "message": "B heading"})
	d = data()
	if !d["a"].CanMerge || d["a"].Target != "main" || d["a"].Ahead != 1 {
		t.Fatalf("committed lane a should be mergeable into main: %+v", d["a"])
	}
	if d["a"].CanPR {
		t.Fatal("no remote: no pull request")
	}

	// Only the page's own script may merge.
	if code, _ := post(`{"action":"merge","lane":"a"}`, false); code == 200 {
		t.Fatal("a merge without the page's header must be refused")
	}
	if code, out := post(`{"action":"merge","lane":"a"}`, true); code != 200 || !strings.Contains(out["done"], "merged into main") {
		t.Fatalf("merge a: %d %v", code, out)
	}
	msg, _ := git(repo, "log", "-1", "--format=%B")
	if !strings.Contains(msg, "Merge lane a (lane/a)") || !strings.Contains(msg, "Tested in localplace") {
		t.Fatalf("merge commit message: %q", msg)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "index.html")); !strings.Contains(string(b), "<h1>A</h1>") {
		t.Fatalf("main checkout should have lane a's change: %s", b)
	}
	if d = data(); d["a"].Merged == "" {
		t.Fatal("lane a should show as merged")
	}
	// The agent hears what the person decided.
	if text, _ := c.tool("lanes_report", map[string]any{}); !strings.Contains(text, "merged lane a") {
		t.Fatalf("the agent should hear about the merge: %s", text)
	}

	// Lane b now conflicts: the page says so before anyone clicks.
	if d = data(); d["b"].CanMerge || !strings.Contains(d["b"].Why, "conflicts with main in index.html") {
		t.Fatalf("conflict should show before merging: %+v", d["b"])
	}
	// And a merge sent anyway changes nothing.
	head, _ := git(repo, "rev-parse", "HEAD")
	code, out := post(`{"action":"merge","lane":"b"}`, true)
	if code == 200 || !strings.Contains(out["error"], "conflicts") {
		t.Fatalf("conflicting merge should be refused with the file: %d %v", code, out)
	}
	if now, _ := git(repo, "rev-parse", "HEAD"); now != head {
		t.Fatal("a failed merge must not move main")
	}
	if s, _ := git(repo, "status", "--porcelain"); s != "" {
		t.Fatalf("a failed merge must leave the checkout clean: %q", s)
	}

	// A dirty main checkout blocks merging here (lane c doesn't conflict).
	c.tool("lane_stop", map[string]any{"name": "b", "discard": true})
	c.tool("lane_start", map[string]any{"name": "c", "branch": "lane/c", "dir": repo, "command": `"` + self + `"`})
	c.tool("lane_run", map[string]any{"name": "c", "command": "echo hi > other.txt"})
	c.tool("lane_commit", map[string]any{"name": "c", "message": "other"})
	if d = data(); !d["c"].CanMerge {
		t.Fatalf("lane c should be mergeable: %+v", d["c"])
	}
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("local edit\n"), 0o644)
	if d = data(); d["c"].CanMerge || !strings.Contains(d["c"].Why, "main checkout") {
		t.Fatalf("dirty main checkout must block: %+v", d["c"])
	}
	run(t, repo, "git", "checkout", "--", "index.html")
}

// Opening a pull request pushes the lane's branch and calls the person's gh.
func TestComparePullRequest(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || runtime.GOOS == "windows" {
		t.Skip("git and a POSIX shell needed")
	}
	remote := t.TempDir()
	run(t, remote, "git", "init", "-q", "--bare")
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	run(t, repo, "git", "remote", "add", "origin", remote)
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>v1</h1>\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	run(t, repo, "git", "push", "-q", "origin", "main")

	// A stand-in gh that records its arguments and prints a PR address.
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+argsFile+"\necho https://github.com/x/y/pull/7\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	c.tool("lane_start", map[string]any{"name": "a", "branch": "lane/a", "dir": repo, "command": `"` + self + `"`})
	c.tool("lane_run", map[string]any{"name": "a", "command": writeH1("A")})
	c.tool("lane_commit", map[string]any{"name": "a", "message": "A"})

	var live struct{ Dash string }
	json.Unmarshal(readLive("agent")[0], &live)
	base, token, _ := strings.Cut(live.Dash, "/ws/dash?t=")
	req, _ := http.NewRequest("POST", base+"/ws/compare/act?t="+token, strings.NewReader(`{"action":"pr","lane":"a"}`))
	req.Header.Set("X-Localplace", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	json.NewDecoder(res.Body).Decode(&out)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(out["done"], "https://github.com/x/y/pull/7") {
		t.Fatalf("pull request: %d %v", res.StatusCode, out)
	}
	if _, err := git(remote, "rev-parse", "--verify", "refs/heads/lane/a"); err != nil {
		t.Fatal("the lane's branch should be pushed")
	}
	args, _ := os.ReadFile(argsFile)
	for _, want := range []string{"pr", "create", "--base", "main", "--head", "lane/a"} {
		if !strings.Contains(string(args), want+"\n") {
			t.Fatalf("gh args missing %q: %s", want, args)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "index.html")); strings.Contains(string(b), "A") {
		t.Fatal("a pull request must not merge anything locally")
	}
}

// writeH1 is a shell line that writes <h1>X</h1> to index.html: cmd.exe
// reads < and > as redirects even inside quotes, so they're escaped there.
func writeH1(x string) string {
	if runtime.GOOS == "windows" {
		return "echo ^<h1^>" + x + "^</h1^>> index.html"
	}
	return "echo '<h1>" + x + "</h1>' > index.html"
}
