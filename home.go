package main

// Project homes: the main copy of a project's git history, kept on this
// computer, with GitHub (or wherever origin points) receiving from it. You
// and your agents keep committing the way you do; the home picks up every
// branch by itself, other checkouts clone and push to it without the
// internet, and it says whether GitHub is in step.
//
// What it promises:
//   - It reads your project and never changes its files, branches or index.
//     Turning it on adds one git remote, "home"; turning it off removes it.
//   - Only the main branch goes up, only as a normal push (never forced),
//     never tags: they often start a release. By itself only if you say so.
//   - A commit that a branch loses (amended, reset, deleted) is kept for 30
//     days. Nothing pushed to a home can rewrite or delete what's there.
//
// It holds commits, not uncommitted work, and it's on the same disk as the
// project: GitHub stays the copy that survives losing the computer.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	homeEvery    = 5 * time.Second
	homeUpEvery  = 2 * time.Minute // how often to look at GitHub
	homeSettle   = 2 * time.Minute // sending by itself waits this long after the last commit
	homeKeepFor  = 30 * 24 * time.Hour
	homeGit      = 2 * time.Minute
	homePush     = 5 * time.Minute // the project's own pre-push checks run
	homeLockDead = time.Minute
	homeRetry    = 30 * time.Minute // for something GitHub or your own checks refused
)

type homeRec struct {
	ID      string            `json:"id"`
	Root    string            `json:"root"`
	Name    string            `json:"name"`
	Branch  string            `json:"branch"` // the one that goes up
	On      bool              `json:"on"`
	Auto    bool              `json:"auto"`   // send main up by itself
	Remote  string            `json:"remote"` // its name in the project
	Last    map[string]string `json:"last"`   // the project's branches when last read
	Apart   []string          `json:"apart"`  // branches changed both here and in another checkout
	Ahead   int               `json:"ahead"`  // commits GitHub doesn't have
	Behind  int               `json:"behind"` // commits only GitHub has
	Tip     string            `json:"tip"`
	TipAt   int64             `json:"tipAt"`
	Synced  int64             `json:"synced"`
	Checked int64             `json:"checked"` // GitHub last answered
	Tried   int64             `json:"tried"`
	Up      string            `json:"up"` // "GitHub", a host name, or "" when there's no origin
	Err     string            `json:"err"`
	UpErr   string            `json:"upErr"`
	Held    string            `json:"held"` // why sending by itself stopped, for this tip
	HeldTip string            `json:"heldTip"`
	HeldAt  int64             `json:"heldAt"`
}

func homesDir() string            { return filepath.Join(configDir(), "homes") }
func homeDir(id string) string    { return filepath.Join(homesDir(), id) }
func (h *homeRec) repo() string   { return filepath.Join(homeDir(h.ID), h.Name+".git") }
func (h *homeRec) head() string   { return "refs/heads/" + h.Branch }
func (h *homeRec) upRef() string  { return "refs/up/" + h.Branch }
func homeState(id string) string  { return filepath.Join(homeDir(id), "home.json") }
func homeID(root string) string   { return hashID(filepath.Clean(root)) }
func (h *homeRec) upName() string { return orText(h.Up, "GitHub") }

func hashID(s string) string {
	x := sha256.Sum256([]byte(s))
	return hex.EncodeToString(x[:5])
}

func validHomeID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 5
}

func loadHome(id string) (*homeRec, error) {
	if !validHomeID(id) {
		return nil, errors.New("no such project home")
	}
	b, err := os.ReadFile(homeState(id))
	if err != nil {
		return nil, errors.New("that project has no home yet")
	}
	h := &homeRec{}
	if err := json.Unmarshal(b, h); err != nil {
		return nil, err
	}
	if h.Last == nil {
		h.Last = map[string]string{}
	}
	return h, nil
}

func (h *homeRec) save() error {
	b, err := json.MarshalIndent(h, "", " ")
	if err != nil {
		return err
	}
	tmp := homeState(h.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, homeState(h.ID))
}

func allHomes() []*homeRec {
	files, _ := filepath.Glob(filepath.Join(homesDir(), "*", "home.json"))
	out := []*homeRec{}
	for _, f := range files {
		if h, err := loadHome(filepath.Base(filepath.Dir(f))); err == nil {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// withHome changes one home. The app and the command line may both want to,
// so a lock file keeps them apart; its owner touches it while it works.
func withHome(id string, fn func(h *homeRec) error) error {
	if !validHomeID(id) {
		return errors.New("no such project home")
	}
	if err := os.MkdirAll(homeDir(id), 0o700); err != nil {
		return err
	}
	lock := filepath.Join(homeDir(id), "lock")
	for i := 0; ; i++ {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			break
		}
		if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > homeLockDead {
			os.Remove(lock)
			continue
		}
		if i > 150 {
			return errors.New("that project's home is busy: try again in a moment")
		}
		time.Sleep(100 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(homeLockDead / 4)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				now := time.Now()
				os.Chtimes(lock, now, now)
			}
		}
	}()
	defer func() { close(done); os.Remove(lock) }()
	h, err := loadHome(id)
	if err != nil {
		return err
	}
	ferr := fn(h)
	if err := h.save(); err != nil {
		return err
	}
	return ferr
}

// hgit runs git without ever asking for anything. Errors are safe to show:
// an address with a password in it is trimmed.
func hgit(dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotepath=false", "-c", "fetch.prune=false", "-c", "fetch.pruneTags=false"}, args...)...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	c.WaitDelay = 5 * time.Second // a helper it started can't hold us up
	var so, se bytes.Buffer
	c.Stdout, c.Stderr = &so, &se
	out, err := "", c.Run()
	if err == nil {
		return strings.TrimSpace(so.String()), nil
	}
	if ctx.Err() != nil {
		return "", errors.New("git took too long")
	}
	out = se.String() + so.String()
	msg := ""
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "error:") || strings.HasPrefix(l, "! ") || strings.HasPrefix(l, "remote: ") {
			msg = l
			if !strings.HasPrefix(l, "remote: ") {
				break
			}
		}
	}
	return "", errors.New(clip(credRe.ReplaceAllString(orText(msg, lastLine(out, err)), "$1"), 300))
}

var credRe = regexp.MustCompile(`(\w+://)[^/@\s]+@`)

// refs lists branch → commit under a prefix.
func refs(dir, prefix string) (map[string]string, error) {
	out, err := hgit(dir, homeGit, "for-each-ref", "--format=%(objectname) %(refname)", prefix)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if sha, name, ok := strings.Cut(l, " "); ok {
			m[strings.TrimPrefix(name, prefix)] = sha
		}
	}
	return m, nil
}

func isAncestor(dir, a, b string) bool {
	_, err := hgit(dir, homeGit, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// ---------------------------------------------------------------- on and off

func homeOn(root string) (*homeRec, error) {
	root = repoRoot(root)
	if fi, err := os.Stat(filepath.Join(root, ".git")); err != nil || !fi.IsDir() {
		return nil, errors.New("A home needs the project's own git folder. This isn't one (or it's a version's checkout: use the project it came from).")
	}
	if s, _ := hgit(root, homeGit, "rev-parse", "--is-shallow-repository"); s == "true" {
		return nil, errors.New("This checkout only has recent history. Run git fetch --unshallow in it first.")
	}
	id := homeID(root)
	h, err := loadHome(id)
	if err != nil {
		h = &homeRec{ID: id, Root: root, Name: filepath.Base(root), Last: map[string]string{}, Apart: []string{}}
	}
	if h.Branch = mainBranch(root); h.Branch == "" {
		return nil, errors.New("Nothing is committed in this project yet.")
	}
	if err := os.MkdirAll(homeDir(id), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(h.repo(), "HEAD")); err != nil {
		if _, err := hgit(homeDir(id), homeGit, "init", "-q", "--bare", h.repo()); err != nil {
			return nil, err
		}
	}
	for _, kv := range [][2]string{{"receive.denyNonFastForwards", "true"}, {"receive.denyDeletes", "true"}} {
		if _, err := hgit(h.repo(), homeGit, "config", kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	hgit(h.repo(), homeGit, "config", "--unset-all", "transfer.hideRefs")
	for _, r := range []string{"refs/kept", "refs/from", "refs/up"} { // ours: a clone doesn't see or touch them
		if _, err := hgit(h.repo(), homeGit, "config", "--add", "transfer.hideRefs", r); err != nil {
			return nil, err
		}
	}
	if _, err := hgit(h.repo(), homeGit, "symbolic-ref", "HEAD", h.head()); err != nil {
		return nil, err
	}
	// The project's name for it: "home", unless that's taken.
	for _, n := range []string{"home", "localplace-home"} {
		u, err := git(root, "remote", "get-url", n)
		if err != nil {
			if _, err := hgit(root, homeGit, "remote", "add", n, h.repo()); err != nil {
				return nil, err
			}
			h.Remote = n
			break
		}
		if u == h.repo() {
			h.Remote = n
			break
		}
	}
	h.On, h.Err = true, ""
	if err := h.save(); err != nil {
		return nil, err
	}
	if err := withHome(id, func(h *homeRec) error { return h.sync() }); err != nil {
		return nil, err
	}
	return loadHome(id)
}

// homeOff stops keeping it. The home itself stays on disk, so turning it on
// again picks up where it was.
func homeOff(id string) error {
	return withHome(id, func(h *homeRec) error {
		h.On, h.Auto = false, false
		if u, err := git(h.Root, "remote", "get-url", h.Remote); err == nil && h.Remote != "" && u == h.repo() {
			if _, err := hgit(h.Root, homeGit, "remote", "remove", h.Remote); err != nil {
				return err
			}
		}
		h.Remote = ""
		return nil
	})
}

func mainBranch(root string) string {
	if s, err := git(root, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if b := strings.TrimPrefix(s, "origin/"); b != s {
			if _, err := git(root, "rev-parse", "--verify", "refs/heads/"+b); err == nil {
				return b
			}
		}
	}
	for _, b := range []string{"main", "master"} {
		if _, err := git(root, "rev-parse", "--verify", "refs/heads/"+b); err == nil {
			return b
		}
	}
	if b, err := git(root, "symbolic-ref", "--short", "HEAD"); err == nil {
		if _, err := git(root, "rev-parse", "--verify", "refs/heads/"+b); err == nil {
			return b
		}
	}
	return ""
}

// upstreamName is what to call where origin points; "" when it has none.
func upstreamName(root string) string {
	u, err := git(root, "remote", "get-url", "origin")
	if err != nil || u == "" {
		return ""
	}
	host := ""
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		host = p.Hostname()
	} else if at, rest, ok := strings.Cut(u, "@"); ok && !strings.Contains(at, "/") {
		host, _, _ = strings.Cut(rest, ":")
	}
	switch host {
	case "github.com", "ssh.github.com":
		return "GitHub"
	case "gitlab.com":
		return "GitLab"
	case "bitbucket.org":
		return "Bitbucket"
	case "":
		return "origin"
	}
	return host
}

// ---------------------------------------------------------------- keeping it

// sync brings the project's branches into the home. A branch moves only if
// the project changed it since last time, so work pushed here from another
// checkout is never undone; if both changed, both are kept and it says so.
func (h *homeRec) sync() (err error) {
	defer func() {
		h.Err = ""
		if err != nil {
			h.Err = err.Error()
		}
	}()
	if _, err := os.Stat(filepath.Join(h.Root, ".git")); err != nil {
		return fmt.Errorf("%s isn't there anymore. Its commits are safe in the home.", h.Root)
	}
	const from = "refs/from/project/"
	if _, err := hgit(h.repo(), homePush, "fetch", "-q", "--no-tags", "--prune", "--no-write-fetch-head", h.Root, "+refs/heads/*:"+from+"*"); err != nil {
		return err
	}
	// New tags come along; one that moved doesn't replace the old.
	hgit(h.repo(), homePush, "fetch", "-q", "--no-write-fetch-head", h.Root, "refs/tags/*:refs/tags/*")
	now, err := refs(h.repo(), from)
	if err != nil {
		return err
	}
	have, err := refs(h.repo(), "refs/heads/")
	if err != nil {
		return err
	}
	apart := []string{}
	set := func(b, sha, was string) error {
		_, err := hgit(h.repo(), homeGit, "update-ref", "refs/heads/"+b, sha, orText(was, strings.Repeat("0", len(sha))))
		return err
	}
	// Gone first: a branch may be replaced by one inside it (a, then a/b).
	for b, last := range h.Last {
		if _, there := now[b]; there {
			continue
		}
		if mine := have[b]; mine != "" && mine == last && b != h.Branch {
			if err := h.keep(b, mine); err != nil {
				return err
			}
			if _, err := hgit(h.repo(), homeGit, "update-ref", "-d", "refs/heads/"+b, mine); err != nil {
				return err
			}
		}
		delete(h.Last, b)
	}
	for b, r := range now {
		last, mine := h.Last[b], have[b]
		switch {
		case r == mine:
		case r == last: // only another checkout moved it
			continue
		case mine == "", mine == last, isAncestor(h.repo(), mine, r):
			if mine != "" && !isAncestor(h.repo(), mine, r) {
				if err := h.keep(b, mine); err != nil {
					return err
				}
			}
			if err := set(b, r, mine); err != nil {
				return err
			}
		case isAncestor(h.repo(), r, mine): // the home is already past it
		default:
			apart = append(apart, b)
			continue // stays noted until one side takes the other
		}
		h.Last[b] = r
	}
	sort.Strings(apart)
	h.Apart, h.Synced = apart, time.Now().UnixMilli()
	h.dropOldKept()
	return h.count()
}

// keep holds on to a commit a branch is about to lose.
func (h *homeRec) keep(branch, sha string) error {
	if main, err := hgit(h.repo(), homeGit, "rev-parse", "--verify", "-q", h.head()); err == nil && branch != h.Branch && isAncestor(h.repo(), sha, main) {
		return nil // merged: main has it
	}
	_, err := hgit(h.repo(), homeGit, "update-ref", fmt.Sprintf("refs/kept/%d-%s/%s", time.Now().Unix(), sha[:7], branch), sha)
	return err
}

func (h *homeRec) dropOldKept() {
	ks, _ := refs(h.repo(), "refs/kept/")
	for name := range ks {
		at, _, _ := strings.Cut(name, "-")
		if n, err := strconv.ParseInt(at, 10, 64); err == nil && time.Since(time.Unix(n, 0)) > homeKeepFor {
			hgit(h.repo(), homeGit, "update-ref", "-d", "refs/kept/"+name)
		}
	}
}

// count works out how far GitHub is from the home, from what it said last.
func (h *homeRec) count() error {
	tip, err := hgit(h.repo(), homeGit, "rev-parse", "--verify", "-q", h.head())
	if err != nil {
		return fmt.Errorf("the home has no %s branch", h.Branch)
	}
	if tip != h.Tip {
		h.Tip, h.TipAt = tip, time.Now().UnixMilli()
	}
	h.Up = upstreamName(h.Root)
	h.Ahead, h.Behind = 0, 0
	if h.Up == "" {
		return nil
	}
	if _, err := hgit(h.repo(), homeGit, "rev-parse", "--verify", "-q", h.upRef()); err != nil {
		if h.Checked > 0 { // it answered, and has no main yet
			n, _ := hgit(h.repo(), homeGit, "rev-list", "--count", h.head())
			h.Ahead, _ = strconv.Atoi(n)
		}
		return nil
	}
	out, err := hgit(h.repo(), homeGit, "rev-list", "--count", "--left-right", h.upRef()+"..."+h.head())
	if err != nil {
		return err
	}
	fmt.Sscan(out, &h.Behind, &h.Ahead)
	return nil
}

// askUp looks at GitHub, through the project so your own sign-in is used.
func (h *homeRec) askUp() error {
	h.Tried = time.Now().UnixMilli()
	if h.Up = upstreamName(h.Root); h.Up == "" {
		return nil
	}
	track := "refs/remotes/origin/" + h.Branch
	_, err := hgit(h.Root, homeGit, "fetch", "-q", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "origin", "+refs/heads/"+h.Branch+":"+track)
	switch {
	case err != nil && strings.Contains(err.Error(), "couldn't find remote ref"):
		hgit(h.repo(), homeGit, "update-ref", "-d", h.upRef())
	case err != nil:
		h.UpErr = err.Error()
		return err
	default:
		if _, err := hgit(h.repo(), homeGit, "fetch", "-q", "--no-tags", "--no-write-fetch-head", h.Root, "+"+track+":"+h.upRef()); err != nil {
			h.UpErr = err.Error()
			return err
		}
	}
	h.UpErr, h.Checked = "", time.Now().UnixMilli()
	return h.count()
}

// Files that usually hold keys. New ones never go up from here.
var keyFileRe = regexp.MustCompile(`(?i)(^|/)(\.env(\.[^/]*)?|[^/]+\.env|[^/]*\.(pem|key|p12|pfx|jks|keystore)|id_(rsa|dsa|ecdsa|ed25519)|\.netrc|credentials\.json)$`)
var keyFileOK = regexp.MustCompile(`(?i)\.(example|sample|template|dist|defaults?)$|(^|/)(example|sample|template)\.env$`)

func (h *homeRec) keyFiles() ([]string, error) {
	span := h.head()
	if _, err := hgit(h.repo(), homeGit, "rev-parse", "--verify", "-q", h.upRef()); err == nil {
		span = h.upRef() + ".." + h.head()
	}
	out, err := hgit(h.repo(), homeGit, "log", "--format=", "--name-only", "--diff-filter=ACMR", "--diff-merges=first-parent", span)
	if err != nil {
		return nil, err
	}
	seen, bad := map[string]bool{}, []string{}
	for _, f := range strings.Split(out, "\n") {
		if f != "" && !seen[f] && keyFileRe.MatchString(f) && !keyFileOK.MatchString(f) {
			bad = append(bad, f)
		}
		seen[f] = true
	}
	return bad, nil
}

// send puts the home's main branch on GitHub: a normal push, one branch.
func (h *homeRec) send() error {
	if err := h.sync(); err != nil {
		return err
	}
	if h.Up == "" {
		return errors.New("This project has no origin to send to.")
	}
	if containsStr(h.Apart, h.Branch) {
		return fmt.Errorf("%s changed both in your project and in another checkout. Bring them together first: git pull %s %s", h.Branch, h.Remote, h.Branch)
	}
	if err := h.askUp(); err != nil {
		return fmt.Errorf("Couldn't reach %s: %w", h.Up, err)
	}
	if h.Behind > 0 {
		return fmt.Errorf("%s has %s you don't. Bring them in first: git pull", h.Up, commits(h.Behind))
	}
	if h.Ahead == 0 {
		return nil
	}
	bad, err := h.keyFiles()
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return fmt.Errorf("Not sent: these look like they hold keys: %s. If they should be public, push them yourself with git.", clip(strings.Join(bad, ", "), 200))
	}
	tip := h.Tip
	if _, err := hgit(h.Root, homeGit, "cat-file", "-e", tip+"^{commit}"); err != nil { // it came from another checkout
		if _, err := hgit(h.Root, homeGit, "fetch", "-q", "--no-tags", "--no-write-fetch-head", h.repo(), h.head()); err != nil {
			return err
		}
	}
	if _, err := hgit(h.Root, homePush, "-c", "push.followTags=false", "push", "-q", "--no-follow-tags", "origin", tip+":refs/heads/"+h.Branch); err != nil {
		return fmt.Errorf("%s didn't take it: %w", h.Up, err)
	}
	h.Held, h.HeldTip = "", ""
	return h.askUp()
}

func commits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

// dueToSend: by itself only once the last commit has settled, so a quick
// amend doesn't go out, and not again for something that was refused.
func (h *homeRec) dueToSend(now time.Time) bool {
	return h.Auto && h.Err == "" && h.UpErr == "" && h.Checked > 0 && h.Ahead > 0 && h.Behind == 0 && (h.HeldTip != h.Tip || now.Sub(time.UnixMilli(h.HeldAt)) > homeRetry) &&
		!containsStr(h.Apart, h.Branch) && now.Sub(time.UnixMilli(h.TipAt)) >= homeSettle
}

func homeSend(id string) error {
	return withHome(id, func(h *homeRec) error {
		if !h.On {
			return errors.New("that project's home is off")
		}
		return h.send()
	})
}

func homeAuto(id string, on bool) error {
	return withHome(id, func(h *homeRec) error { h.Auto, h.Held, h.HeldTip = on && h.On, "", ""; return nil })
}

// homeMark is a quick look at whether anything moved, here or in the home.
func (h *homeRec) mark() string {
	a, err := hgit(h.Root, homeGit, "for-each-ref", "--format=%(objectname)%(refname)", "refs/heads", "refs/tags")
	if err != nil {
		return "?" + err.Error()
	}
	b, _ := hgit(h.repo(), homeGit, "for-each-ref", "--format=%(objectname)%(refname)", "refs/heads")
	return hashID(a + "|" + b)
}

// tendHome is one look at a home: take in what changed, look at GitHub now
// and then, send if it's due.
func tendHome(h *homeRec, marks map[string]string, now time.Time) {
	m := h.mark()
	changed := marks[h.ID] != m
	ask := now.Sub(time.UnixMilli(h.Tried)) >= homeUpEvery
	due := h.dueToSend(now)
	if !changed && !ask && !due {
		return
	}
	withHome(h.ID, func(h *homeRec) error {
		if !h.On {
			return nil
		}
		if changed {
			if err := h.sync(); err != nil {
				return err
			}
		}
		if ask {
			h.askUp()
		}
		if h.dueToSend(now) {
			if err := h.send(); err != nil && h.UpErr == "" {
				h.Held, h.HeldTip, h.HeldAt = err.Error(), h.Tip, now.UnixMilli() // wait for a new commit, or for you
			}
		}
		return nil
	})
	marks[h.ID] = h.mark()
}

func watchHomes(quit <-chan struct{}) {
	t := time.NewTicker(homeEvery)
	defer t.Stop()
	marks := map[string]string{}
	for {
		for _, h := range allHomes() {
			if h.On && folderReady(h.Root) {
				tendHome(h, marks, time.Now())
			}
		}
		select {
		case <-quit:
			return
		case <-t.C:
		}
	}
}

// ---------------------------------------------------------------- shown

// say is where a home stands, in a line.
func (h *homeRec) say() string {
	switch {
	case !h.On:
		return "off"
	case h.Err != "":
		return h.Err
	case len(h.Apart) > 0:
		return fmt.Sprintf("%s changed in two checkouts: both are kept. In your project: git pull %s %s", strings.Join(h.Apart, ", "), h.Remote, h.Apart[0])
	case h.Up == "":
		return "kept here; the project has no origin to send to"
	case h.Held != "" && h.HeldTip == h.Tip:
		return h.Held
	case h.UpErr != "":
		s := fmt.Sprintf("can't reach %s right now; keeps trying", h.Up)
		if h.Ahead > 0 {
			s += ", " + commits(h.Ahead) + " waiting"
		}
		return s
	case h.Checked == 0:
		return "looking at " + h.Up + "…"
	case h.Ahead > 0 && h.Behind > 0:
		return fmt.Sprintf("%s has %s you don't, and you have %s it doesn't: git pull first", h.Up, commits(h.Behind), commits(h.Ahead))
	case h.Behind > 0:
		return fmt.Sprintf("%s has %s you don't: git pull", h.Up, commits(h.Behind))
	case h.Ahead > 0:
		return fmt.Sprintf("%s to send to %s", commits(h.Ahead), h.Up)
	}
	return "in step with " + h.Up
}

type homeInfo struct {
	ID      string `json:"id"`
	Root    string `json:"root"`
	Name    string `json:"name"`
	On      bool   `json:"on"`
	Auto    bool   `json:"auto"`
	Branch  string `json:"branch"`
	Up      string `json:"up"`
	Say     string `json:"say"`
	OK      bool   `json:"ok"`
	CanSend bool   `json:"canSend"`
	Path    string `json:"path"`
}

func (h *homeRec) info() homeInfo {
	i := homeInfo{ID: h.ID, Root: h.Root, Name: h.Name, On: h.On, Auto: h.Auto, Branch: h.Branch, Up: h.Up, Say: h.say(), Path: h.repo()}
	i.OK = h.On && h.Err == "" && h.UpErr == "" && len(h.Apart) == 0 && h.Behind == 0 && !(h.Held != "" && h.HeldTip == h.Tip)
	i.CanSend = h.On && h.Up != "" && h.Ahead > 0 && h.Behind == 0 && len(h.Apart) == 0
	return i
}

// homesInfo lists the homes that are on, then projects that could have one.
func homesInfo(roots []string) []homeInfo {
	out, off, seen := []homeInfo{}, []homeInfo{}, map[string]bool{}
	for _, h := range allHomes() {
		if h.On {
			out = append(out, h.info())
			seen[filepath.Clean(h.Root)] = true
		}
	}
	for _, r := range roots {
		if r == "" || !folderReady(r) {
			continue
		}
		r = filepath.Clean(r)
		if seen[r] || inTemp(r) {
			continue
		}
		seen[r] = true
		if fi, err := os.Stat(filepath.Join(r, ".git")); err == nil && fi.IsDir() {
			off = append(off, homeInfo{ID: homeID(r), Root: r, Name: filepath.Base(r)})
		}
	}
	sort.Slice(off, func(i, j int) bool { return strings.ToLower(off[i].Name) < strings.ToLower(off[j].Name) })
	return append(out, off...)
}

// homeAct is the app's buttons. Only for projects on its own list.
func (c *center) homeAct(id, act string, on bool) error {
	root := ""
	for _, i := range c.state().Homes {
		if i.ID == id {
			root = i.Root
		}
	}
	if root == "" {
		return errors.New("That project isn't on the list anymore.")
	}
	switch act {
	case "on":
		_, err := homeOn(root)
		return err
	case "off":
		return homeOff(id)
	case "send":
		return homeSend(id)
	case "auto":
		return homeAuto(id, on)
	}
	return errors.New("unknown action")
}

// ---------------------------------------------------------------- terminal

func init() { subcommands["home"] = cmdHome }

const homeUsage = `localplace home: the main copy of a project's git history, on this computer

  localplace home                    where every home stands
  localplace home on                 make one for the project in this folder
  localplace home off                stop keeping it (its files stay)
  localplace home send               send its main branch to GitHub now
  localplace home auto on|off        send main by itself, 2 minutes after a commit
  localplace home clone <folder>     another checkout of this project, no internet needed
  localplace home kept               commits its branches lost in the last 30 days
  localplace home restore <name>     bring one back as a branch

Only the main branch is ever sent, never forced, never tags.`

func cmdHome(args []string) {
	if err := homeCommand(args); err != nil {
		fmt.Fprintln(os.Stderr, "localplace home:", err)
		os.Exit(1)
	}
}

func homeCommand(args []string) error {
	what := ""
	if len(args) > 0 {
		what = args[0]
	}
	arg := ""
	if len(args) > 1 {
		arg = args[1]
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	id := homeID(repoRoot(dir))
	show := func() error {
		h, err := loadHome(id)
		if err == nil {
			fmt.Printf("%s: %s\n", h.Name, h.say())
		}
		return err
	}
	switch what {
	case "":
		hs := 0
		for _, h := range allHomes() {
			if h.On {
				hs++
				fmt.Printf("%-20s %s\n%-20s %s\n", h.Name, h.say(), "", h.repo())
			}
		}
		if hs == 0 {
			fmt.Println("No project homes yet. In a project's folder: localplace home on")
		}
		return nil
	case "on":
		h, err := homeOn(dir)
		if err != nil {
			return err
		}
		withHome(h.ID, func(h *homeRec) error { return h.askUp() })
		fmt.Printf("Home: %s\nIt's the git remote %q in this project. The localplace app keeps it up to date while it runs.\n", h.repo(), h.Remote)
		return show()
	case "off":
		if err := homeOff(id); err != nil {
			return err
		}
		h, err := loadHome(id)
		if err == nil {
			fmt.Println("Off. What it kept is still in", h.repo())
		}
		return err
	case "send":
		if err := homeSend(id); err != nil {
			return err
		}
		return show()
	case "auto":
		if arg != "on" && arg != "off" {
			return errors.New("say on or off")
		}
		if err := homeAuto(id, arg == "on"); err != nil {
			return err
		}
		return show()
	case "clone":
		if arg == "" {
			return errors.New("which folder? localplace home clone <folder>")
		}
		h, err := loadHome(id)
		if err != nil {
			return err
		}
		to, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		if _, err := hgit(dir, homePush, "clone", "-q", h.repo(), to); err != nil {
			return err
		}
		fmt.Printf("%s: a checkout of %s. Its origin is the home, so push and pull stay on this computer.\n", to, h.Name)
		return nil
	case "kept":
		h, err := loadHome(id)
		if err != nil {
			return err
		}
		ks, err := refs(h.repo(), "refs/kept/")
		if err != nil {
			return err
		}
		names := []string{}
		for n := range ks {
			names = append(names, n)
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		for _, n := range names {
			line, _ := hgit(h.repo(), homeGit, "log", "-1", "--format=%h %s (%ar)", ks[n])
			fmt.Printf("%s\n    %s\n", n, line)
		}
		if len(names) == 0 {
			fmt.Println("Nothing lost in the last 30 days.")
		}
		return nil
	case "restore":
		return withHome(id, func(h *homeRec) error {
			ks, err := refs(h.repo(), "refs/kept/")
			if err != nil {
				return err
			}
			sha := ks[arg]
			if sha == "" {
				return errors.New("no such name: localplace home kept lists them")
			}
			_, b, _ := strings.Cut(arg, "/")
			b = "restored/" + sha[:7] + "/" + b
			if _, err := hgit(h.repo(), homeGit, "update-ref", "refs/heads/"+b, sha); err != nil {
				return err
			}
			fmt.Printf("It's the branch %s in the home. In the project: git fetch %s && git switch %s\n", b, h.Remote, b)
			return nil
		})
	}
	fmt.Println(homeUsage)
	return nil
}

func (s *mcpServer) toolHome(json.RawMessage) (string, error) {
	in := map[string]bool{}
	for _, r := range s.roots() {
		in[filepath.Clean(r)] = true
	}
	var b strings.Builder
	for _, h := range allHomes() {
		if h.On && in[filepath.Clean(h.Root)] {
			fmt.Fprintf(&b, "%s: %s\n  Get another checkout without the internet: git clone %q\n  In the project it's the git remote %q; every branch you commit is copied there within seconds. "+
				"It takes normal pushes, never forced ones. Sending %s to %s is the user's call: don't push there yourself unless they ask.\n", h.Name, h.say(), h.repo(), h.Remote, h.Branch, h.upName())
		}
	}
	if b.Len() == 0 {
		return "This project has no home on this computer: work with git as usual. The user can make one in the localplace app (Apps, Project homes).", nil
	}
	return b.String(), nil
}
