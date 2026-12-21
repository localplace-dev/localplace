package main

// Drawings for agents (the drawings tool) and for people (the app's
// Drawings button on a version).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// drawJob is one drawing request: the version's files (a commit, or a
// folder with what's not committed yet) and what it's compared with.
type drawJob struct {
	root string // the project (repo) folder
	dir  string // a folder to read as is ("" to read rev)
	rev  string // a commit or branch to read ("" to read dir)
	base string // what the revision is against ("" for none)
}

type drawResult struct {
	cur, base *drawSet
	changes   []drawChange
	other     []string // changed files no sheet shows
	baseName  string
}

func (j drawJob) run() (*drawResult, error) {
	project := filepath.Base(j.root)
	var cur *drawSet
	if j.rev != "" {
		src, err := newGitSource(j.root, j.rev)
		if err != nil {
			return nil, err
		}
		cur = readDrawSet(project, shortRev(j.rev), src)
	} else {
		cur = readDrawSet(project, "working", dirSource{j.dir})
	}
	res := &drawResult{cur: cur}
	if j.base == "" {
		return res, nil
	}
	src, err := newGitSource(j.root, j.base)
	if err != nil {
		return res, nil // no base to compare with: the set alone
	}
	res.base = readDrawSet(project, shortRev(j.base), src)
	res.baseName = shortRev(j.base)
	if name, err := git(j.root, "name-rev", "--name-only", "--no-undefined", j.base); err == nil && name != "" {
		res.baseName = strings.TrimPrefix(name, "remotes/origin/")
	}
	res.changes = compareSets(res.base, cur)

	// Changed files that no sheet shows, so nothing hides behind the set.
	var changed []string
	if j.rev != "" {
		out, _ := git(j.root, "diff", "--name-only", j.base, j.rev)
		changed = strings.Fields(out)
	} else {
		out, _ := git(j.dir, "diff", "--name-only", j.base)
		changed = strings.Fields(out)
		if un, err := git(j.dir, "ls-files", "--others", "--exclude-standard"); err == nil {
			changed = append(changed, strings.Fields(un)...)
		}
	}
	onSheet := map[string]bool{"package.json": true, ".env.example": true}
	for _, p := range cur.Pages {
		onSheet[p.File] = true
		for _, c := range p.Code {
			onSheet[c] = true
		}
	}
	for _, r := range cur.Routes {
		onSheet[r.File] = true
	}
	for _, f := range cur.defs {
		onSheet[f] = true
	}
	for _, t := range cur.Tests {
		onSheet[t.File] = true
	}
	for _, f := range changed {
		if !onSheet[f] && !drawSkipFile(f) {
			res.other = append(res.other, f)
		}
	}
	return res, nil
}

func shortRev(rev string) string {
	if len(rev) == 40 && strings.Trim(rev, "0123456789abcdef") == "" {
		return rev[:8]
	}
	return rev
}

// mergeBase is where a version started from the project's current branch.
func mergeBase(root, rev string) string {
	head, err := git(root, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	mb, err := git(root, "merge-base", head, rev)
	if err != nil {
		return ""
	}
	if r, _ := git(root, "rev-parse", rev); r == mb {
		return "" // the version is the project's own branch: nothing to compare
	}
	return mb
}

func (r *drawResult) text() string {
	t := r.cur.text(r.changes, r.baseName)
	if len(r.other) > 0 {
		t += "  Also changed, not on a sheet: " + strings.Join(r.other, ", ") + "\n"
	}
	return t
}

// ---------------------------------------------------------------- agents

func (s *mcpServer) toolDrawings(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Name string }](args)
	if err != nil {
		return "", err
	}
	var job drawJob
	if a.Name != "" {
		l, err := s.laneOrErr(a.Name)
		if err != nil {
			return "", err
		}
		dir := l.worktree
		if dir == "" {
			dir = l.Dir
		}
		job = drawJob{root: repoRoot(dir), dir: dir, base: l.base}
		if l.repo != "" {
			job.root = l.repo
		}
	} else {
		dir, _ := os.Getwd()
		job = drawJob{root: repoRoot(dir), dir: repoRoot(dir)}
	}
	res, err := job.run()
	if err != nil {
		return "", err
	}
	out := res.text()
	if len(out) > 40000 {
		out = out[:40000] + "\n… (set cut short; ask for a lane to see its revision)"
	}
	return out, nil
}

// ---------------------------------------------------------------- people

// drawShots are phone-size screenshots of a running version's pages, for
// its plans. Kept for a while so reopening the set is quick.
var drawShots = struct {
	sync.Mutex
	m map[string][]byte
}{m: map[string][]byte{}}

func pageShots(port int, ds *drawSet) map[string][]byte {
	out := map[string][]byte{}
	pv := privvyPath()
	if pv == "" || port == 0 || len(ds.Pages) == 0 {
		return out
	}
	dir, err := os.MkdirTemp("", "localplace-draw-")
	if err != nil {
		return out
	}
	defer os.RemoveAll(dir)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	for i, p := range ds.Pages {
		if i >= 12 || strings.Contains(p.Path, ":") {
			continue
		}
		key := fmt.Sprintf("%d %s %s", port, p.Path, p.Sum)
		drawShots.Lock()
		b := drawShots.m[key]
		drawShots.Unlock()
		if b != nil {
			out[p.Path] = b
			continue
		}
		wg.Add(1)
		go func(i int, p drawPage, key string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sh := takeLook(pv, dir, i, p.Path, fmt.Sprintf("http://localhost:%d%s", port, p.Path), lookSizes["phone"], false)
			if sh.png == nil {
				return
			}
			mu.Lock()
			out[p.Path] = sh.png
			mu.Unlock()
			drawShots.Lock()
			drawShots.m[key] = sh.png
			drawShots.Unlock()
		}(i, p, key)
	}
	wg.Wait()
	return out
}

// drawTestPort stands in for a running version in tests.
var drawTestPort int

// drawingsPage is the set for a version the app knows: a live lane (by its
// folder) or a saved version (by id).
func drawingsPage(lanePath, versionID string) ([]byte, error) {
	var job drawJob
	var meta drawMeta
	port := 0
	switch {
	case versionID != "":
		v, err := loadVersion(versionID)
		if err != nil {
			return nil, err
		}
		job = drawJob{root: v.Root, rev: v.Commit, base: mergeBase(v.Root, v.Commit)}
		meta = drawMeta{Version: strings.TrimPrefix(v.Name, "lane/"), Summary: v.Ready.Summary}
		if l := appVersions.lane(v.ID); l != nil && l.running() {
			port = l.Port
		} else if drawTestPort != 0 {
			port = drawTestPort
		}
	case lanePath != "":
		var found *dashLane
		for _, a := range agents() {
			for i := range a.Lanes {
				if a.Lanes[i].Path == lanePath {
					found = &a.Lanes[i]
				}
			}
		}
		if found == nil {
			return nil, fmt.Errorf("that version isn't running anymore")
		}
		root := found.Root
		if root == "" {
			root = repoRoot(lanePath)
		}
		head, _ := git(lanePath, "rev-parse", "HEAD")
		job = drawJob{root: root, dir: lanePath, base: mergeBase(root, head)}
		meta = drawMeta{Version: strings.TrimPrefix(firstNonEmpty(found.Branch, found.Name), "lane/")}
		if found.Ready != nil {
			meta.Summary = found.Ready.Summary
		}
		if found.Running {
			port = found.Port
		}
	default:
		return nil, fmt.Errorf("no version given")
	}
	res, err := job.run()
	if err != nil {
		return nil, err
	}
	meta.Base, meta.Other, meta.When = res.baseName, res.other, time.Now()
	meta.Rules = readRules(job.root)
	if job.base == "" {
		meta.Version = ""
	}
	return renderDrawings(res.cur, res.changes, meta, pageShots(port, res.cur)), nil
}

// localplace drawings [folder]: the drawing set as text, for a terminal or
// for an agent that reads files (CLAUDE.md, AGENTS.md).
func init() {
	subcommands["drawings"] = func(args []string) {
		dir, _ := os.Getwd()
		if len(args) > 0 {
			dir = args[0]
		}
		if len(args) == 0 {
			dir = repoRoot(dir)
		}
		dir, _ = filepath.Abs(dir)
		res, err := drawJob{root: dir, dir: dir}.run()
		if err != nil {
			fatal("%v", err)
		}
		fmt.Print(res.text())
	}
}
