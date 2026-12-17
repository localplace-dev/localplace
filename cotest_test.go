package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestCotesting(t *testing.T) {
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
	text, isErr := c.tool("lane_start", map[string]any{"name": "try-a", "branch": "lane/try-a", "dir": repo, "command": `"` + self + `"`})
	if isErr {
		t.Fatalf("lane_start: %s", text)
	}
	// A failing test whose output holds something a co-tester must never see.
	secret := "echo SECRET123; exit 3"
	if runtime.GOOS == "windows" {
		secret = "echo SECRET123& exit 3"
	}
	c.tool("lane_run", map[string]any{"name": "try-a", "command": secret})

	phone := regexp.MustCompile(`http://[0-9.]+:[0-9]+/\?pp=[a-z0-9]+`).FindString(text)
	if phone == "" {
		t.Fatalf("no phone link in: %s", text)
	}
	base := strings.SplitN(phone, "/?", 2)[0]
	invite := strings.Replace(phone, "/?", cotestPath+"?", 1)

	// Not paired: refused, the page isn't even shown.
	if res, err := http.Get(base + cotestPath + "/data"); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unpaired device: %v %v", res, err)
	}

	jar, _ := cookiejar.New(nil)
	tester := &http.Client{Jar: jar}
	res, err := tester.Get(invite) // pairs, then lands on the co-test page
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "Tell the agent what you found") || res.Request.URL.Query().Get("pp") != "" {
		t.Fatalf("invite link: %d %s %s", res.StatusCode, res.Request.URL, page)
	}

	post := func(body string, header bool, origin string) int {
		req, _ := http.NewRequest("POST", base+cotestPath+"/act", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if header {
			req.Header.Set("X-Localplace", "1")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := tester.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := post(`{"action":"note","text":"x"}`, false, ""); code == 200 {
		t.Fatal("a post without the page's header must be refused")
	}
	if code := post(`{"action":"note","text":"x"}`, true, "http://evil.example"); code == 200 {
		t.Fatal("a post from another site must be refused")
	}
	if code := post(`{"action":"name","text":"Alex"}`, true, base); code != 200 {
		t.Fatalf("name: %d", code)
	}
	if code := post(`{"action":"note","text":"the + buttons are hard to hit"}`, true, base); code != 200 {
		t.Fatalf("note: %d", code)
	}
	if code := post(`{"action":"pick"}`, true, base); code != 200 {
		t.Fatalf("vote: %d", code)
	}

	// What a co-tester can see: results and notes, never command output.
	// A browser on the network can't claim it came through the team relay.
	spoof, _ := http.NewRequest("GET", base+cotestPath+"/data", nil)
	spoof.Header.Set(relayHeader, "1")
	res, _ = tester.Do(spoof)
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(raw), "SECRET123") || strings.Contains(string(raw), repo) || strings.Contains(string(raw), `"logs"`) {
		t.Fatalf("co-test data leaks host-only things:\n%s", raw)
	}
	var d struct {
		Fail    int
		Picked  int
		Relayed bool
		Me      struct{ Name, Vote string }
	}
	json.Unmarshal(raw, &d)
	if d.Relayed {
		t.Fatal("a spoofed relay header must not mark the request as relayed")
	}
	if d.Fail != 1 || d.Picked != 1 || d.Me.Name != "Alex" || d.Me.Vote != "picked" {
		t.Fatalf("co-test data: %s", raw)
	}

	// The agent hears it once, labelled as co-tester feedback, apart from the user.
	text, _ = c.tool("lanes", map[string]any{})
	i := strings.Index(text, "From co-testers")
	if i < 0 || !strings.Contains(text[i:], "Alex") || !strings.Contains(text[i:], "hard to hit") || strings.Contains(text, "From the user") {
		t.Fatalf("agent reply:\n%s", text)
	}
	if text, _ := c.tool("lanes", map[string]any{}); strings.Contains(text, "From co-testers") {
		t.Fatal("delivered twice")
	}
	if text, _ := c.tool("lanes_report", map[string]any{}); !strings.Contains(text, "votes: 1 picked") {
		t.Fatalf("lanes_report:\n%s", text)
	}
	if text, _ := c.tool("lane_report", map[string]any{"name": "try-a"}); !strings.Contains(text, "co-tester Alex") {
		t.Fatalf("lane_report:\n%s", text)
	}

	// Rate limit: 10 actions a minute per device (3 used above).
	limited := false
	for i := 0; i < 10; i++ {
		if post(`{"action":"pick"}`, true, base) == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("no rate limit")
	}
}
