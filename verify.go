package main

// verify: the steps after an edit, in one call. For each lane named, at the
// same time: run the tests (a command, or the project's checks file), look
// at the page at phone and desktop size, and, if everything passed and
// nothing was found, commit with the message given and stop the lane if
// asked. The reply is a few lines per lane plus the screenshots. One call
// where an agent used to make five or six (lane_run, look, look, lane_commit,
// lane_stop), each of which re-sends its whole context.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type verifyResult struct {
	l        *lane
	testOut  string
	testOK   bool
	testRan  bool
	testWhat string
	shots    []lookShot
	commit   string
	stopped  string
	err      error
}

func (s *mcpServer) toolVerify(args json.RawMessage) ([]map[string]any, error) {
	a, err := parse[struct {
		Name    string
		Names   []string
		Test    string
		Path    string
		Sizes   []string
		Commit  string
		Stop    bool
		NoShots bool `json:"no_shots"`
	}](args)
	if err != nil {
		return nil, err
	}
	names := a.Names
	if a.Name != "" {
		names = append([]string{a.Name}, names...)
	}
	if len(names) == 0 {
		for _, l := range s.lab.laneList() {
			names = append(names, l.Name)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no lanes running (lane_start first)")
	}
	if lim := lookLimit(); lim > 0 && len(names) > lim {
		return nil, fmt.Errorf("the free version verifies one lane per call. localplace Pro verifies every lane at once: https://localplace.dev/pro/")
	}
	var ls []*lane
	for _, n := range names {
		l, err := s.laneOrErr(n)
		if err != nil {
			return nil, err
		}
		ls = append(ls, l)
	}
	if len(a.Sizes) == 0 {
		a.Sizes = []string{"phone", "desktop"}
	}
	var sizes []lookSize
	for _, n := range a.Sizes {
		sz, ok := lookSizes[strings.ToLower(n)]
		if !ok {
			return nil, fmt.Errorf("size %q: use phone, tablet or desktop", n)
		}
		sizes = append(sizes, sz)
	}
	path := a.Path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	pv := privvyPath()
	dir, err := os.MkdirTemp("", "localplace-verify-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	res := make([]*verifyResult, len(ls))
	sem := make(chan struct{}, 3) // hidden windows at a time
	var wg sync.WaitGroup
	for i, l := range ls {
		res[i] = &verifyResult{l: l}
		wg.Add(1)
		go func(i int, r *verifyResult) {
			defer wg.Done()
			var inner sync.WaitGroup
			// Tests.
			inner.Add(1)
			go func() {
				defer inner.Done()
				switch {
				case a.Test != "":
					rr := r.l.runIn(a.Test, 5*time.Minute)
					s.meter.did("verify", 1, rr.Bytes)
					r.testRan, r.testOK, r.testWhat = true, rr.ExitCode == 0 && !rr.TimedOut, "`"+a.Test+"`"
					if !r.testOK {
						r.testOut = tailLines(rr.Output, 20)
					}
				default:
					if _, err := os.Stat(filepath.Join(r.l.checkDir(), checksFile)); err == nil {
						run, err := r.l.runChecks()
						if err == nil {
							r.testRan, r.testOK, r.testWhat = true, run.passed(), "checks ("+run.summary()+")"
							for _, x := range run.Results {
								if !x.OK {
									r.testOut += fmt.Sprintf("--- %s ---\n%s\n", x.Name, tailLines(x.Tail, 20))
								}
							}
						}
					}
				}
			}()
			// Screenshots.
			if r.l.Port > 0 && pv != "" {
				r.shots = make([]lookShot, len(sizes))
				for j, sz := range sizes {
					inner.Add(1)
					go func(j int, sz lookSize) {
						defer inner.Done()
						sem <- struct{}{}
						defer func() { <-sem }()
						r.shots[j] = takeLook(pv, dir, i*10+j, "lane "+r.l.Name, fmt.Sprintf("http://localhost:%d%s", r.l.Port, path), sz, false)
					}(j, sz)
				}
			}
			inner.Wait()
			for _, sh := range r.shots {
				n := r.l.note("look", path+" "+sh.size.name, sh.clean(), 0, sh.problems())
				if ts := tiles(sh.png, sh.size.height); len(ts) > 0 {
					r.l.keepShot(n, ts[0])
				}
				s.meter.did("look", 1, int64(sh.repBytes))
			}
			if r.testRan {
				r.l.note("run", r.testWhat, r.testOK, 0, "")
			}
			// Commit only what passed.
			if a.Commit != "" && r.clean() {
				if r.l.Branch == "" {
					r.err = fmt.Errorf("not on a branch of its own, so nothing was committed")
				} else if r.l.dirty() {
					if _, err := git(r.l.worktree, "add", "-A"); err == nil {
						if _, err := git(r.l.worktree, "commit", "-q", "-m", a.Commit); err != nil {
							r.err = fmt.Errorf("commit failed: %v", err)
						} else {
							head, _ := git(r.l.worktree, "log", "-1", "--format=%h")
							r.commit = head
							r.l.note("commit", head+" "+a.Commit, true, 0, "")
						}
					}
				} else {
					r.commit = "nothing new"
				}
				if a.Stop && r.err == nil {
					if kept, err := s.lab.stopLane(r.l.Name, false); err == nil {
						r.stopped = "stopped"
						if kept != "" {
							r.stopped = "stopped (checkout kept at " + kept + ")"
						}
					}
				}
			}
		}(i, res[i])
	}
	wg.Wait()

	var b strings.Builder
	allClean := true
	for _, r := range res {
		allClean = allClean && r.clean()
		b.WriteString(r.line(a.Commit != ""))
		b.WriteString("\n")
	}
	if !allClean {
		b.WriteString("\nFix what's listed, then verify again")
		if a.Commit != "" {
			b.WriteString(" (lanes with problems weren't committed)")
		}
		b.WriteString(".")
	} else if a.Commit == "" {
		b.WriteString("\nAll clean. verify again with commit to commit them.")
	}
	if pv == "" {
		b.WriteString("\nNo screenshots: " + privvyMissing)
	}
	out := []map[string]any{{"type": "text", "text": strings.TrimSpace(b.String())}}
	if !a.NoShots {
		for _, r := range res {
			for _, sh := range r.shots {
				if sh.png == nil {
					continue
				}
				s.meter.readImage("verify", sh.png)
				out = append(out, map[string]any{"type": "text", "text": r.l.Name + " · " + sh.size.name})
				out = append(out, map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(tiles(sh.png, sh.size.height)[0])})
			}
		}
	}
	return out, nil
}

func (r *verifyResult) clean() bool {
	if r.testRan && !r.testOK {
		return false
	}
	for _, sh := range r.shots {
		if !sh.clean() {
			return false
		}
	}
	return r.err == nil
}

// line is the lane's result in a few lines: what passed, what didn't and why.
func (r *verifyResult) line(committing bool) string {
	var b strings.Builder
	mark := map[bool]string{true: "✓", false: "✗"}
	fmt.Fprintf(&b, "%s %s:", mark[r.clean()], r.l.Name)
	if r.testRan {
		fmt.Fprintf(&b, " tests %s %s", mark[r.testOK], r.testWhat)
	} else {
		b.WriteString(" no tests run (give test, or add a checks file)")
	}
	for _, sh := range r.shots {
		if sh.clean() {
			fmt.Fprintf(&b, " · %s ✓", sh.size.name)
		} else {
			fmt.Fprintf(&b, " · %s ✗", sh.size.name)
		}
	}
	if len(r.shots) == 0 {
		b.WriteString(" · no page (the lane serves nothing)")
	}
	switch {
	case r.commit != "":
		fmt.Fprintf(&b, " · committed %s", r.commit)
	case committing && r.clean() && r.err == nil:
	case committing:
		b.WriteString(" · not committed")
	}
	if r.stopped != "" {
		b.WriteString(" · " + r.stopped)
	}
	if r.err != nil {
		fmt.Fprintf(&b, "\n  %v", r.err)
	}
	if r.testOut != "" {
		fmt.Fprintf(&b, "\n  test output (last lines):\n%s", indent(r.testOut, "    "))
	}
	for _, sh := range r.shots {
		if sh.clean() {
			continue
		}
		if sh.err != nil {
			fmt.Fprintf(&b, "\n  %s: couldn't take the screenshot: %v", sh.size.name, sh.err)
			continue
		}
		rep := sh.rep
		var items []string
		if rep.LoadError != "" {
			items = append(items, "load: "+rep.LoadError)
		}
		for _, e := range rep.Errors {
			items = append(items, "console: "+clip(e, 160))
		}
		for _, e := range rep.Failed {
			items = append(items, "failed: "+clip(e, 160))
		}
		for _, e := range rep.Issues {
			items = append(items, clip(e, 160))
		}
		fmt.Fprintf(&b, "\n  %s:", sh.size.name)
		for _, it := range items {
			fmt.Fprintf(&b, "\n    - %s", it)
		}
	}
	return b.String()
}
