package main

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

type homeLab struct {
	t        *testing.T
	root, up string
	h        *homeRec
}

func (l *homeLab) git(dir string, args ...string) string {
	l.t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		l.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (l *homeLab) commit(dir, file, text string) string {
	l.t.Helper()
	os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755)
	os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
	l.git(dir, "add", "-A")
	l.git(dir, "commit", "-qm", file+" "+text)
	return l.git(dir, "rev-parse", "HEAD")
}

func (l *homeLab) who(dir string) {
	l.git(dir, "config", "user.email", "t@example.com")
	l.git(dir, "config", "user.name", "t")
	l.git(dir, "config", "commit.gpgsign", "false")
}

func (l *homeLab) sync() {
	l.t.Helper()
	if err := withHome(l.h.ID, func(h *homeRec) error { return h.sync() }); err != nil {
		l.t.Fatal(err)
	}
	l.load()
}

func (l *homeLab) load() { l.h, _ = loadHome(l.h.ID) }

func (l *homeLab) at(ref string) string {
	s, _ := hgit(l.h.repo(), homeGit, "rev-parse", "--verify", "-q", ref)
	return s
}

func (l *homeLab) kept() string {
	ks, _ := refs(l.h.repo(), "refs/kept/")
	lines := []string{}
	for n, sha := range ks {
		lines = append(lines, n+"="+sha+"\n")
	}
	sort.Strings(lines) // a map comes in any order
	return strings.Join(lines, "")
}

// newHomeLab is a project with one commit, a stand-in for GitHub, and a home.
func newHomeLab(t *testing.T) *homeLab {
	t.Helper()
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	l := &homeLab{t: t, root: t.TempDir(), up: filepath.Join(t.TempDir(), "up.git")}
	l.git(l.root, "init", "-q", "-b", "main")
	l.who(l.root)
	l.commit(l.root, "a.txt", "1")
	l.git(l.root, "init", "-q", "--bare", "-b", "main", l.up)
	l.git(l.root, "remote", "add", "origin", l.up)
	l.git(l.root, "push", "-q", "origin", "main")
	h, err := homeOn(l.root)
	if err != nil {
		t.Fatal(err)
	}
	l.h = h
	l.root = h.Root
	return l
}

func TestHomeKeepsEverything(t *testing.T) {
	l := newHomeLab(t)
	l.git(l.root, "switch", "-qc", "lane/x")
	x := l.commit(l.root, "x.txt", "1")
	l.git(l.root, "tag", "v1")
	l.sync()
	if l.at("refs/heads/lane/x") != x || l.at("refs/tags/v1") == "" {
		t.Fatal("branch or tag missing")
	}
	// Rewritten: the branch follows, the old commit is kept.
	l.git(l.root, "commit", "-q", "--amend", "-m", "other words")
	l.sync()
	if l.at("refs/heads/lane/x") != l.git(l.root, "rev-parse", "HEAD") || !strings.Contains(l.kept(), x) {
		t.Fatalf("lost %s: %s", x, l.kept())
	}
	// Deleted without being merged, and replaced by one inside its name.
	y := l.git(l.root, "rev-parse", "HEAD")
	l.git(l.root, "switch", "-q", "main")
	l.git(l.root, "branch", "-D", "lane/x")
	l.git(l.root, "branch", "lane/x/y")
	l.sync()
	if l.at("refs/heads/lane/x") != "" || l.at("refs/heads/lane/x/y") == "" || !strings.Contains(l.kept(), y) {
		t.Fatalf("%s", l.kept())
	}
	// Merged and deleted: nothing to keep.
	before := l.kept()
	l.git(l.root, "branch", "-D", "lane/x/y")
	l.sync()
	if l.kept() != before {
		t.Fatal("kept a commit main has")
	}
	// Main itself rewritten: its old commit is kept too.
	m := l.commit(l.root, "m.txt", "1")
	l.sync()
	l.git(l.root, "reset", "-q", "--hard", "HEAD~1")
	l.sync()
	if l.at("refs/heads/main") == m || !strings.Contains(l.kept(), m) {
		t.Fatal("main lost a commit")
	}
	// Bring one back.
	for _, line := range strings.Split(strings.TrimSpace(before), "\n") {
		if name, sha, _ := strings.Cut(line, "="); sha == y {
			t.Chdir(l.root)
			if err := homeCommand([]string{"restore", name}); err != nil {
				t.Fatal(err)
			}
			if l.at("refs/heads/restored/"+y[:7]+"/lane/x") != y {
				t.Fatal("not restored")
			}
		}
	}
	// The project itself is as it was, plus one remote; off takes that away.
	if s := l.git(l.root, "status", "--porcelain"); s != "" || l.h.Remote != "home" {
		t.Fatalf("%q %q", s, l.h.Remote)
	}
	if err := homeOff(l.h.ID); err != nil || strings.Contains(l.git(l.root, "remote"), "home") {
		t.Fatal("off left the remote")
	}
	if l.at(l.h.head()) == "" {
		t.Fatal("off lost the home")
	}
}

func TestHomeTwoCheckouts(t *testing.T) {
	l := newHomeLab(t)
	two := filepath.Join(t.TempDir(), "two")
	l.git(l.root, "clone", "-q", l.h.repo(), two)
	l.who(two)
	b := l.commit(two, "b.txt", "1")
	l.git(two, "push", "-q", "origin", "main")
	l.sync()
	if l.at("refs/heads/main") != b {
		t.Fatal("undid the other checkout's push")
	}
	// Nothing sent to a home can rewrite or delete.
	l.git(two, "commit", "-q", "--amend", "-m", "rewritten")
	for _, args := range [][]string{{"push", "-q", "--force", "origin", "main"}, {"push", "-q", "origin", ":main"}} {
		c := exec.Command("git", args...)
		c.Dir = two
		if c.Run() == nil {
			t.Fatalf("home allowed %v", args)
		}
	}
	// Both sides changed main: both stay, and it says so. Nothing is sent.
	mine := l.commit(l.root, "c.txt", "1")
	l.sync()
	if l.at("refs/heads/main") != b || l.at("refs/from/project/main") != mine || len(l.h.Apart) != 1 {
		t.Fatalf("%+v", l.h)
	}
	if err := homeSend(l.h.ID); err == nil || !strings.Contains(err.Error(), "git pull home main") {
		t.Fatal(err)
	}
	l.git(l.root, "pull", "-q", "--no-rebase", "--no-edit", "home", "main")
	l.sync()
	if len(l.h.Apart) != 0 || l.at("refs/heads/main") != l.git(l.root, "rev-parse", "main") {
		t.Fatalf("still apart: %+v", l.h)
	}
}

func TestHomeSends(t *testing.T) {
	l := newHomeLab(t)
	upAt := func(ref string) string {
		s, _ := hgit(l.up, homeGit, "rev-parse", "--verify", "-q", ref)
		return s
	}
	l.git(l.root, "config", "push.followTags", "true")
	l.git(l.root, "branch", "lane/secret-plan")
	c := l.commit(l.root, "b.txt", "1")
	l.git(l.root, "tag", "-am", "rel", "v9")
	if err := homeSend(l.h.ID); err != nil {
		t.Fatal(err)
	}
	l.load()
	if upAt("refs/heads/main") != c || upAt("refs/tags/v9") != "" || upAt("refs/heads/lane/secret-plan") != "" {
		t.Fatal("sent the wrong things")
	}
	if l.h.say() != "in step with origin" {
		t.Fatal(l.h.say())
	}

	// A commit pushed here from another checkout goes up too.
	two := filepath.Join(t.TempDir(), "two")
	l.git(l.root, "clone", "-q", l.h.repo(), two)
	l.who(two)
	d := l.commit(two, "d.txt", "1")
	l.git(two, "push", "-q", "origin", "main")
	if err := homeSend(l.h.ID); err != nil || upAt("refs/heads/main") != d {
		t.Fatal(err)
	}
	l.git(l.root, "pull", "-q", "home", "main")

	// GitHub is ahead: never overwritten, and it says how many.
	three := filepath.Join(t.TempDir(), "three")
	l.git(l.root, "clone", "-q", l.up, three)
	l.who(three)
	e := l.commit(three, "e.txt", "1")
	l.git(three, "push", "-q", "origin", "main")
	l.commit(l.root, "f.txt", "1")
	if err := homeSend(l.h.ID); err == nil || upAt("refs/heads/main") != e {
		t.Fatal("overwrote GitHub", err)
	}
	if l.load(); l.h.Ahead != 1 || l.h.Behind != 1 {
		t.Fatalf("%d ahead, %d behind", l.h.Ahead, l.h.Behind)
	}
	l.git(l.root, "pull", "-q", "--no-rebase", "--no-edit", "origin", "main")

	// Key files stop it, even when a later commit removes them.
	l.commit(l.root, "deploy/signing.key", "abc")
	l.git(l.root, "rm", "-q", "deploy/signing.key")
	l.git(l.root, "commit", "-qm", "oops")
	if err := homeSend(l.h.ID); err == nil || !strings.Contains(err.Error(), "signing.key") || upAt("refs/heads/main") != e {
		t.Fatal(err)
	}
	for f, bad := range map[string]bool{".env": true, "a/.env.local": true, ".env.example": false, "x.pem": true, "id_ed25519": true, "id_ed25519.pub": false, "keyboard.go": false, "prod.env": true, "environment.ts": false} {
		if (keyFileRe.MatchString(f) && !keyFileOK.MatchString(f)) != bad {
			t.Errorf("%s: want %v", f, bad)
		}
	}
}

func TestHomeAuto(t *testing.T) {
	l := newHomeLab(t)
	marks := map[string]string{}
	now := time.Now()
	tend := func(at time.Time) { l.load(); tendHome(l.h, marks, at); l.load() }
	upMain := func() string { return l.git(l.up, "rev-parse", "main") }
	tend(now)
	c := l.commit(l.root, "b.txt", "1")
	tend(now.Add(10 * time.Minute))
	if upMain() == c {
		t.Fatal("sent without being told to")
	}
	if err := homeAuto(l.h.ID, true); err != nil {
		t.Fatal(err)
	}
	d := l.commit(l.root, "c.txt", "1")
	tend(time.Now())
	if upMain() == d {
		t.Fatal("didn't wait for the commit to settle")
	}
	tend(time.Now().Add(homeSettle + time.Second))
	if upMain() != d {
		t.Fatalf("not sent: %+v", l.h)
	}

	if runtime.GOOS == "windows" {
		return
	}
	// Your own pre-push check says no: it isn't asked again right away.
	log := filepath.Join(t.TempDir(), "ran")
	os.WriteFile(filepath.Join(l.root, ".git", "hooks", "pre-push"), []byte("#!/bin/sh\necho x >> '"+log+"'\nexit 1\n"), 0o755)
	l.commit(l.root, "d.txt", "1")
	tend(time.Now())
	for i := 1; i < 5; i++ {
		tend(time.Now().Add(homeSettle + time.Duration(i)*time.Minute*3))
	}
	if b, _ := os.ReadFile(log); strings.Count(string(b), "x") != 1 || upMain() != d || !strings.Contains(l.h.say(), "didn't take it") {
		t.Fatalf("ran %q, says %q", b, l.h.say())
	}

	// GitHub gone: work goes on, and it says what's waiting.
	os.Rename(l.up, l.up+".away")
	x := l.commit(l.root, "e.txt", "1")
	tend(time.Now().Add(time.Hour))
	if l.at("refs/heads/main") != x || !strings.Contains(l.h.say(), "2 commits waiting") {
		t.Fatal(l.h.say())
	}
}

func TestHomeEdges(t *testing.T) {
	l := newHomeLab(t)
	if _, err := hgit(l.root, homeGit, "fetch", "https://me:hunter2@127.0.0.1:1/x.git"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatal(err)
	}
	for u, want := range map[string]string{"https://github.com/a/b": "GitHub", "git@github.com:a/b.git": "GitHub", "ssh://git@git.example.com/x": "git.example.com", "https://t:k@gitlab.com/a": "GitLab"} {
		l.git(l.root, "remote", "set-url", "origin", u)
		if got := upstreamName(l.root); got != want {
			t.Errorf("%s: %s", u, got)
		}
	}
	// A project already using the name "home" keeps it.
	other := t.TempDir()
	l.git(other, "init", "-q", "-b", "trunk")
	l.who(other)
	if _, err := homeOn(other); err == nil {
		t.Fatal("a home for nothing")
	}
	l.commit(other, "a", "1")
	l.git(other, "remote", "add", "home", "/somewhere")
	h, err := homeOn(other)
	if err != nil || h.Remote != "localplace-home" || h.Branch != "trunk" || l.git(other, "remote", "get-url", "home") != "/somewhere" {
		t.Fatalf("%+v %v", h, err)
	}
	// The folder vanishes: the home has its commits.
	os.RemoveAll(h.Root)
	if err := withHome(h.ID, func(h *homeRec) error { return h.sync() }); err == nil {
		t.Fatal("didn't notice")
	}
	if s, _ := hgit(h.repo(), homeGit, "rev-parse", "trunk"); s == "" {
		t.Fatal("lost")
	}
}

// The app only acts on projects it lists.
func TestHomeInTheApp(t *testing.T) {
	_, cl, base := runCenter(t)
	for _, id := range []string{"", "../../x", "0011223344"} {
		if res, _ := post(t, cl, base+"/api/home", map[string]any{"id": id, "act": "on"}, nil); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%q: %d", id, res.StatusCode)
		}
	}
}
