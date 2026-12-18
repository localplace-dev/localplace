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
	"time"
)

func TestReadChecks(t *testing.T) {
	dir := t.TempDir()
	if cs, err := readChecks(dir); cs != nil || err != nil {
		t.Fatalf("no file: want nil, nil; got %v %v", cs, err)
	}
	os.MkdirAll(filepath.Join(dir, ".localplace"), 0o755)
	write := func(s string) { os.WriteFile(filepath.Join(dir, checksFile), []byte(s), 0o644) }

	write("# comment\n\ntest: npm test\nlint:  npm run lint -- --max-warnings=0 \n")
	cs, err := readChecks(dir)
	if err != nil || len(cs) != 2 || cs[1].Name != "lint" || cs[1].Command != "npm run lint -- --max-warnings=0" {
		t.Fatalf("parse: %v %+v", err, cs)
	}
	for _, bad := range []string{"just a command\n", "test:\n", "a: x\na: y\n", "# only comments\n", ": x\n"} {
		write(bad)
		if _, err := readChecks(dir); err == nil {
			t.Fatalf("%q should be refused", bad)
		}
	}
}

func TestGuessChecks(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"vite","build":"vite build","test":"vitest run","lint":"eslint ."}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), nil, 0o644)
	got := checksText(guessChecks(dir))
	for _, want := range []string{"lint: pnpm run lint", "test: pnpm run test", "build: pnpm run build"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "dev") {
		t.Fatalf("dev servers aren't checks:\n%s", got)
	}
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	got = checksText(guessChecks(dir))
	if strings.Contains(got, "pnpm") || !strings.Contains(got, "test: go test ./...") {
		t.Fatalf("npm's placeholder test isn't a check; go's is:\n%s", got)
	}
}

// Local CI in lanes: the agent runs the checks, the All lanes tab shows
// whether they passed on the code as it is now, the person can run them,
// and the merge commit says what passed.
func TestLaneChecks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil || runtime.GOOS == "windows" {
		t.Skip("git and a POSIX shell needed")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>v1</h1>\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, ".localplace"), 0o755)
	os.WriteFile(filepath.Join(repo, checksFile), []byte("exists: test -f index.html\ngood: grep -q GOOD index.html || { echo 'no GOOD in index.html'; exit 3; }\nci: test \"$CI\" = true\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	if text, isErr := c.tool("lane_start", map[string]any{"name": "a", "branch": "lane/a", "dir": repo, "command": `"` + self + `"`}); isErr {
		t.Fatalf("lane_start: %s", text)
	}
	text, isErr := c.tool("lane_checks", map[string]any{"name": "a"})
	if isErr || !strings.Contains(text, "good failed (2 of 3 passed)") || !strings.Contains(text, "no GOOD in index.html") {
		t.Fatalf("lane_checks should report the failure with its output: %s", text)
	}

	var live struct{ Dash string }
	json.Unmarshal(readLive("agent")[0], &live)
	base, token, _ := strings.Cut(live.Dash, "/ws/dash?t=")
	type cs struct {
		Has, Running, Current, Passed bool
		Summary                       string
	}
	data := func() cs {
		res, err := http.Get(base + "/ws/compare/data?t=" + token)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var d struct {
			Lanes []struct{ Checks cs }
			Rows  []string
		}
		b, _ := io.ReadAll(res.Body)
		json.Unmarshal(b, &d)
		if len(d.Lanes) != 1 {
			t.Fatalf("compare data: %s", b)
		}
		return d.Lanes[0].Checks
	}
	if st := data(); !st.Has || !st.Current || st.Passed {
		t.Fatalf("failing checks on the current commit: %+v", st)
	}

	// Fix it and commit: the old run no longer counts.
	c.tool("lane_run", map[string]any{"name": "a", "command": "echo '<h1>GOOD</h1>' > index.html"})
	c.tool("lane_commit", map[string]any{"name": "a", "message": "good heading"})
	if st := data(); st.Current || st.Passed || !strings.Contains(st.Summary, "older code") {
		t.Fatalf("a run on older code must not count: %+v", st)
	}

	// The person runs them from the merge side.
	req, _ := http.NewRequest("POST", base+"/ws/compare/act?t="+token, strings.NewReader(`{"action":"checks","lane":"a"}`))
	req.Header.Set("X-Localplace", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("run checks: %v %v", err, res)
	}
	res.Body.Close()
	deadline := time.Now().Add(20 * time.Second)
	st := data()
	for (st.Running || !st.Current) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		st = data()
	}
	if !st.Passed || st.Summary != "3 checks passed in under a second" {
		t.Fatalf("checks should pass on the new commit: %+v", st)
	}

	// The merge commit says what passed, and on which commit.
	req, _ = http.NewRequest("POST", base+"/ws/compare/act?t="+token, strings.NewReader(`{"action":"merge","lane":"a"}`))
	req.Header.Set("X-Localplace", "1")
	res, err = http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("merge: %v %s", err, b)
	}
	res.Body.Close()
	msg, _ := git(repo, "log", "-1", "--format=%B")
	for _, want := range []string{"Local checks on", "3 checks passed", "good: passed"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("merge message missing %q: %s", want, msg)
		}
	}
	if text, _ := c.tool("lanes_report", map[string]any{}); !strings.Contains(text, "the user ran lane a's checks: 3 checks passed") {
		t.Fatalf("the agent should hear the user ran the checks: %s", text)
	}
}

// Opening a pull request posts the passing run as the commit status
// localplace/checks, with the person's own gh.
func TestChecksStatusOnPullRequest(t *testing.T) {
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
	os.MkdirAll(filepath.Join(repo, ".localplace"), 0o755)
	os.WriteFile(filepath.Join(repo, checksFile), []byte("test: true\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	run(t, repo, "git", "push", "-q", "origin", "main")

	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\necho \"$*\" >> "+log+"\necho https://github.com/x/y/pull/8\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	c.tool("lane_start", map[string]any{"name": "a", "branch": "lane/a", "dir": repo, "command": `"` + self + `"`})
	c.tool("lane_run", map[string]any{"name": "a", "command": "echo '<h1>A</h1>' > index.html"})
	c.tool("lane_commit", map[string]any{"name": "a", "message": "A"})
	if text, isErr := c.tool("lane_checks", map[string]any{"name": "a"}); isErr || !strings.Contains(text, "1 check passed") {
		t.Fatalf("lane_checks: %s", text)
	}
	sha, _ := git(filepath.Join(repo), "rev-parse", "lane/a")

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
	if !strings.Contains(out["done"], "with local checks as localplace/checks") {
		t.Fatalf("pull request: %v", out)
	}
	calls, _ := os.ReadFile(log)
	want := "api -X POST repos/{owner}/{repo}/statuses/" + sha + " -f state=success -f context=localplace/checks -f description=1 check passed"
	if !strings.Contains(string(calls), want) {
		t.Fatalf("gh should post the status:\nwant %s\ngot  %s", want, calls)
	}
	if !strings.Contains(string(calls), "Local checks on") {
		t.Fatalf("the pull request body should say what passed: %s", calls)
	}
}
