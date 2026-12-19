package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain doubles as a tiny dev server for lane tests: with
// LOCALPLACE_TEST_SERVE set, the test binary serves its working folder on
// $PORT instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("LOCALPLACE_TEST_SERVE") != "" {
		http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), http.FileServer(http.Dir(".")))
		return
	}
	os.Exit(m.Run())
}

type mcpClient struct {
	t   *testing.T
	in  io.WriteCloser
	out *bufio.Scanner
	id  int
	end func() // ends the session (closes its stdin and waits)
}

func startMCP(t *testing.T) *mcpClient {
	t.Helper()
	t.Setenv("LOCALPLACE_HOME", t.TempDir()) // the savings receipt goes here, not in the real config
	return startMCPHere(t)
}

// startMCPHere starts a session in the current LOCALPLACE_HOME; end() ends it.
func startMCPHere(t *testing.T) *mcpClient {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan struct{})
	go func() { runMCP(inR, outW); outW.Close(); close(done) }()
	var once sync.Once
	end := func() { once.Do(func() { inW.Close(); <-done }) }
	t.Cleanup(end)
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	c := &mcpClient{t: t, in: inW, out: sc, end: end}
	init := c.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	if init["serverInfo"].(map[string]any)["name"] != "localplace" {
		t.Fatalf("initialize: %v", init)
	}
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return c
}

func (c *mcpClient) call(method string, params any) map[string]any {
	c.t.Helper()
	c.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params})
	fmt.Fprintln(c.in, string(b))
	for c.out.Scan() {
		var m struct {
			ID     int            `json:"id"`
			Result map[string]any `json:"result"`
			Error  *rpcError      `json:"error"`
		}
		if err := json.Unmarshal(c.out.Bytes(), &m); err != nil {
			c.t.Fatalf("not JSON on stdout: %q", c.out.Text())
		}
		if m.ID != c.id {
			continue
		}
		if m.Error != nil {
			c.t.Fatalf("%s: %s", method, m.Error.Message)
		}
		return m.Result
	}
	c.t.Fatal("server closed")
	return nil
}

// tool calls a tool and returns its text and whether it reported an error.
func (c *mcpClient) tool(name string, args map[string]any) (string, bool) {
	c.t.Helper()
	r := c.call("tools/call", map[string]any{"name": name, "arguments": args})
	var texts []string // every text block: the user's panel notes ride along as an extra one
	for _, c := range r["content"].([]any) {
		if t, ok := c.(map[string]any)["text"].(string); ok {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n"), r["isError"] == true
}

func TestMCPListsTools(t *testing.T) {
	c := startMCP(t)
	r := c.call("tools/list", map[string]any{})
	var names []string
	for _, tl := range r["tools"].([]any) {
		names = append(names, tl.(map[string]any)["name"].(string))
	}
	got := strings.Join(names, ",")
	for _, want := range []string{"apps", "share", "lane_start", "lanes", "lane_logs", "lane_stop", "check", "compare", "open_privvy"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing tool %s in %s", want, got)
		}
	}
	want := "Lanes (0 of 2)"
	if laneLimit() == 0 { // Pro: no limit
		want = "Lanes (0)"
	}
	if text, isErr := c.tool("apps", nil); isErr || !strings.Contains(text, want) {
		t.Fatalf("apps: %v %s", isErr, text)
	}
	if _, isErr := c.tool("check", map[string]any{"target": "nope"}); !isErr {
		t.Fatal("check on an unknown lane should be an error")
	}
	if privvyLimit() == 1 {
		if text, isErr := c.tool("open_privvy", map[string]any{"targets": []string{"3000", "3001"}}); !isErr || !strings.Contains(text, "Pro") {
			t.Fatalf("free: opening two at once should point to Pro: %s", text)
		}
	}
	if remoteLaneStart == nil {
		if text, isErr := c.tool("lane_start", map[string]any{"name": "x", "command": "true", "machine": "pi"}); !isErr || !strings.Contains(text, "not available yet") {
			t.Fatalf("machine: should say remote lanes are not available yet: %s", text)
		}
	}
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command(args[0], args[1:]...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

// Two versions of a site from two git refs, side by side, compared.
func TestLanesCompareTwoVersions(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	write := func(s string) {
		os.WriteFile(filepath.Join(repo, "index.html"), []byte("<html><title>Shop</title>\n<h1>"+s+"</h1>\n</html>\n"), 0o644)
	}
	write("Checkout")
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	run(t, repo, "git", "branch", "old")
	write("Faster checkout")
	run(t, repo, "git", "commit", "-qam", "v2")

	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1") // lanes inherit it: the test binary serves its folder
	cmd := `"` + self + `"`
	c := startMCP(t)
	for _, l := range [][2]string{{"old", "old"}, {"new", "main"}} {
		text, isErr := c.tool("lane_start", map[string]any{"name": l[0], "ref": l[1], "dir": repo, "command": cmd})
		if isErr {
			t.Fatalf("lane_start %s: %s", l[0], text)
		}
		if !strings.Contains(text, "is up on localhost:") || !strings.Contains(text, "http://") {
			t.Fatalf("lane_start output: %s", text)
		}
	}
	third, isErr := c.tool("lane_start", map[string]any{"name": "third", "dir": repo, "command": cmd})
	if laneLimit() > 0 && (!isErr || !strings.Contains(third, "free version runs 2")) {
		t.Fatalf("third lane should hit the free limit: %s", third)
	}
	if laneLimit() == 0 && isErr {
		t.Fatalf("Pro: third lane should start: %s", third)
	}
	text, isErr := c.tool("compare", map[string]any{"targets": []string{"old", "new"}, "paths": []string{"/", "/missing"}})
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{`title "Shop"`, "different", "- <h1>Checkout</h1>", "+ <h1>Faster checkout</h1>", "404"} {
		if !strings.Contains(text, want) {
			t.Fatalf("compare output missing %q:\n%s", want, text)
		}
	}
	if text, _ := c.tool("check", map[string]any{"target": "new", "body": true}); !strings.Contains(text, "200 OK") || !strings.Contains(text, "Faster checkout") {
		t.Fatalf("check: %s", text)
	}
	if text, _ := c.tool("lanes", nil); !strings.Contains(text, "old: port") || !strings.Contains(text, "ref main") {
		t.Fatalf("lanes: %s", text)
	}
	wt := filepath.Join(os.TempDir(), "localplace-lanes", filepath.Base(repo)+"-old")
	if _, err := os.Stat(filepath.Join(wt, "index.html")); err != nil {
		t.Fatalf("worktree missing: %v", err)
	}
	if text, isErr := c.tool("lane_stop", map[string]any{"name": "old"}); isErr {
		t.Fatal(text)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree not removed after lane_stop: %v", err)
	}
}

func TestLaneThatNeverListens(t *testing.T) {
	c := startMCP(t)
	text, isErr := c.tool("lane_start", map[string]any{"name": "broken", "dir": t.TempDir(), "command": "echo boom-from-app && exit 3"})
	if !isErr || !strings.Contains(text, "exited before it started listening") || !strings.Contains(text, "boom-from-app") {
		t.Fatalf("want a helpful error with the app's output, got: %s", text)
	}
	if text, _ := c.tool("lanes", nil); !strings.Contains(text, "No lanes") {
		t.Fatalf("failed lane should be cleaned up: %s", text)
	}
}

func TestLookLimitsAndTiles(t *testing.T) {
	c := startMCP(t)
	if lookLimit() == 1 {
		if text, isErr := c.tool("look", map[string]any{"targets": []string{"3000", "3001"}}); !isErr || !strings.Contains(text, "Pro") {
			t.Fatalf("free: look at two targets should point to Pro: %s", text)
		}
	}
	if text, isErr := c.tool("look", map[string]any{"target": "3000", "sizes": []string{"watch"}}); !isErr || !strings.Contains(text, "phone, tablet or desktop") {
		t.Fatalf("bad size: %s", text)
	}
	// A tall shot is cut into readable pieces; a normal one isn't.
	tall := image.NewRGBA(image.Rect(0, 0, 390, 5000))
	var buf bytes.Buffer
	png.Encode(&buf, tall)
	if n := len(tiles(buf.Bytes(), 844)); n != 4 {
		t.Fatalf("5000px page at 844px screen: %d tiles, want 4", n)
	}
	small := image.NewRGBA(image.Rect(0, 0, 390, 844))
	buf.Reset()
	png.Encode(&buf, small)
	if n := len(tiles(buf.Bytes(), 844)); n != 1 {
		t.Fatalf("one screen: %d tiles", n)
	}
}

// One agent, two branches: edit each lane's files directly, run a command
// in both at once, diff, commit, and stop without losing anything.
func TestLaneWorkspace(t *testing.T) {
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
	cmd := `"` + self + `"`
	c := startMCP(t)
	paths := map[string]string{}
	for _, name := range []string{"fix-a", "fix-b"} {
		text, isErr := c.tool("lane_start", map[string]any{"name": name, "branch": "lane/" + name, "dir": repo, "command": cmd})
		if isErr || !strings.Contains(text, "branch lane/"+name) {
			t.Fatalf("lane_start %s: %s", name, text)
		}
		wt := filepath.Join(os.TempDir(), "localplace-lanes", filepath.Base(repo)+"-"+name)
		paths[name] = wt
		// The agent edits the lane's files directly.
		os.WriteFile(filepath.Join(wt, "index.html"), []byte("<h1>"+name+"</h1>\n"), 0o644)
		os.WriteFile(filepath.Join(wt, "new-"+name+".txt"), []byte("hi\n"), 0o644)
	}

	// Same command in both lanes at once: one passes, one fails.
	test, echo := `grep -q fix-a index.html`, "echo port=$PORT"
	if runtime.GOOS == "windows" {
		test, echo = `findstr fix-a index.html`, "echo port=%PORT%"
	}
	text, isErr := c.tool("lanes_run", map[string]any{"command": test})
	if isErr || !regexp.MustCompile(`fix-a\s+passed`).MatchString(text) || !regexp.MustCompile(`fix-b\s+exit 1`).MatchString(text) {
		t.Fatalf("lanes_run:\n%s", text)
	}
	if text, _ := c.tool("lane_run", map[string]any{"name": "fix-b", "command": echo}); !strings.Contains(text, "passed") || !strings.Contains(text, "port=") {
		t.Fatalf("lane_run: %s", text)
	}
	if text, _ := c.tool("lane_diff", map[string]any{"name": "fix-a"}); !strings.Contains(text, "+<h1>fix-a</h1>") || !strings.Contains(text, "new-fix-a.txt") {
		t.Fatalf("lane_diff: %s", text)
	}
	// Uncommitted work blocks lane_stop.
	if text, isErr := c.tool("lane_stop", map[string]any{"name": "fix-a"}); !isErr || !strings.Contains(text, "uncommitted") {
		t.Fatalf("lane_stop with changes should refuse: %s", text)
	}
	// The test record: every run is kept per lane, with notes, until the lane stops.
	c.tool("lane_note", map[string]any{"name": "fix-b", "text": "tried a shorter heading; test still wants fix-a"})
	if text, _ := c.tool("lane_report", map[string]any{"name": "fix-b"}); !strings.Contains(text, "FAIL run") || !strings.Contains(text, "ok   run") ||
		!strings.Contains(text, "shorter heading") || !strings.Contains(text, "2 files, +") {
		t.Fatalf("lane_report:\n%s", text)
	}
	if text, _ := c.tool("lanes_report", map[string]any{}); !regexp.MustCompile(`fix-a\s+1\s+1\s+0`).MatchString(text) || !strings.Contains(text, "fix-b #1   FAIL run") {
		t.Fatalf("lanes_report:\n%s", text)
	}
	if text, isErr := c.tool("lane_commit", map[string]any{"name": "fix-a", "message": "fix a", "report": true}); isErr || !strings.Contains(text, "lane/fix-a") {
		t.Fatalf("lane_commit: %s", text)
	}
	if text, isErr := c.tool("lane_stop", map[string]any{"name": "fix-a"}); isErr {
		t.Fatalf("lane_stop after commit: %s", text)
	}
	// The commit survives the lane, on its branch.
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%s", "lane/fix-a").Output()
	if err != nil || strings.TrimSpace(string(out)) != "fix a" {
		t.Fatalf("branch lane/fix-a after stop: %q %v", out, err)
	}
	if body, _ := exec.Command("git", "-C", repo, "log", "-1", "--format=%b", "lane/fix-a").Output(); !strings.Contains(string(body), "Tested in localplace:\n- run `") {
		t.Fatalf("commit report: %q", body)
	}
	if _, err := os.Stat(paths["fix-a"]); !os.IsNotExist(err) {
		t.Fatal("clean checkout should be removed")
	}
	// fix-b still has uncommitted work: closing the session keeps it.
	c.in.Close()
	time.Sleep(500 * time.Millisecond)
	if b, err := os.ReadFile(filepath.Join(paths["fix-b"], "index.html")); err != nil || !strings.Contains(string(b), "fix-b") {
		t.Fatalf("uncommitted work in fix-b was deleted on disconnect: %v", err)
	}
	exec.Command("git", "-C", repo, "worktree", "remove", "--force", paths["fix-b"]).Run()
}

func TestWorkspaceServer(t *testing.T) {
	b := newLab()
	defer b.stopAll()
	w, err := b.workspace()
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(w.URL())
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Tabs     []wsTab
		FocusSeq int
	}
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if res.StatusCode != 200 || len(st.Tabs) != 0 {
		t.Fatalf("state: %d %+v", res.StatusCode, st)
	}
	bad := strings.Replace(w.URL(), "t=", "t=x", 1)
	if res, _ := http.Get(bad); res.StatusCode != 403 {
		t.Fatalf("wrong token: %d", res.StatusCode)
	}
	if !strings.HasPrefix(w.URL(), "http://127.0.0.1:") {
		t.Fatalf("workspace must listen on 127.0.0.1: %s", w.URL())
	}
	w.setFocus("main")
	res, _ = http.Get(w.URL())
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if st.FocusSeq != 1 {
		t.Fatalf("focusSeq = %d", st.FocusSeq)
	}
}
