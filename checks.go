package main

// Local CI: the project's checks (tests, lint, build), listed in
// .localplace/checks and run on the person's own computer instead of a
// cloud CI service. A run belongs to one commit: it only counts for merging
// while the lane is still on that commit with nothing uncommitted.
//
// Results are shown in the All lanes tab, written into the merge commit,
// and, when the person opens a pull request (or runs
// "localplace checks -post"), posted to GitHub as the commit status
// "localplace/checks" with their own gh. A team can require that status in
// branch protection. It's reported by the author's computer, not by a
// server GitHub runs: say so wherever it shows.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	checksFile    = ".localplace/checks"
	checksContext = "localplace/checks"
	checkTimeout  = 15 * time.Minute
)

func init() {
	subcommands["checks"] = cmdChecks
}

type check struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

var checkName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,39}$`)

// readChecks reads the checks file at the top of a checkout. No file: nil, nil.
//
//	# comments and blank lines are skipped
//	test: npm test
//	lint: npm run lint
func readChecks(root string) ([]check, error) {
	f, err := os.Open(filepath.Join(root, checksFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cs []check
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		ln := strings.TrimSpace(sc.Text())
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		name, cmd, ok := strings.Cut(ln, ":")
		name, cmd = strings.TrimSpace(name), strings.TrimSpace(cmd)
		if !ok || cmd == "" || !checkName.MatchString(name) {
			return nil, fmt.Errorf("%s line %d: write each check as \"name: command\", e.g. \"test: npm test\"", checksFile, n)
		}
		if seen[name] {
			return nil, fmt.Errorf("%s line %d: there's already a check called %q", checksFile, n, name)
		}
		seen[name] = true
		cs = append(cs, check{name, cmd})
	}
	if len(cs) == 0 {
		return nil, fmt.Errorf("%s has no checks in it. Add lines like \"test: npm test\"", checksFile)
	}
	return cs, sc.Err()
}

// guessChecks suggests checks from the files a project already has.
func guessChecks(root string) []check {
	has := func(p string) bool { _, err := os.Stat(filepath.Join(root, p)); return err == nil }
	var cs []check
	if b, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		var pkg struct{ Scripts map[string]string }
		json.Unmarshal(b, &pkg)
		run := "npm run"
		switch {
		case has("pnpm-lock.yaml"):
			run = "pnpm run"
		case has("yarn.lock"):
			run = "yarn"
		case has("bun.lockb") || has("bun.lock"):
			run = "bun run"
		}
		for _, s := range []string{"lint", "typecheck", "test", "build"} {
			if v, ok := pkg.Scripts[s]; ok && !strings.Contains(v, "no test specified") {
				cs = append(cs, check{s, run + " " + s})
			}
		}
	}
	if has("go.mod") {
		cs = append(cs, check{"vet", "go vet ./..."}, check{"test", "go test ./..."})
	}
	if has("Cargo.toml") {
		cs = append(cs, check{"test", "cargo test"})
	}
	if has("pyproject.toml") || has("pytest.ini") || has("setup.py") {
		cs = append(cs, check{"test", "python -m pytest"})
	}
	if len(cs) == 0 && has("Makefile") {
		cs = append(cs, check{"test", "make test"})
	}
	// first of each name wins
	seen := map[string]bool{}
	out := cs[:0]
	for _, c := range cs {
		if !seen[c.Name] {
			seen[c.Name] = true
			out = append(out, c)
		}
	}
	return out
}

func checksText(cs []check) string {
	var b strings.Builder
	b.WriteString("# localplace checks: run on your own computer before you merge.\n# One per line, \"name: command\". Run them with: localplace checks\n")
	for _, c := range cs {
		fmt.Fprintf(&b, "%s: %s\n", c.Name, c.Command)
	}
	return b.String()
}

type checkResult struct {
	Name     string        `json:"name"`
	OK       bool          `json:"ok"`
	TimedOut bool          `json:"timedOut"`
	Exit     int           `json:"exit"`
	Took     time.Duration `json:"took"`
	Tail     string        `json:"tail"` // last lines of output (failures)
}

// checkRun is one run of all the checks on one commit.
type checkRun struct {
	Sha     string        `json:"sha"`
	Dirty   bool          `json:"dirty"` // run with uncommitted changes: counts for nothing
	When    time.Time     `json:"when"`
	Results []checkResult `json:"results"`
	Total   int           `json:"total"`
	Running bool          `json:"running"`
	Err     string        `json:"err"`
}

func (r *checkRun) passed() bool {
	if r == nil || r.Running || r.Err != "" || len(r.Results) < r.Total {
		return false
	}
	for _, c := range r.Results {
		if !c.OK {
			return false
		}
	}
	return true
}

func (r *checkRun) took() string {
	var d time.Duration
	for _, c := range r.Results {
		d += c.Took
	}
	if d < time.Second {
		return "under a second"
	}
	return d.Round(time.Second).String()
}

// short is a commit's short form.
func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func (r *checkRun) failed() []string {
	var f []string
	for _, c := range r.Results {
		if !c.OK {
			f = append(f, c.Name)
		}
	}
	return f
}

// summary is one line for people: "3 checks passed in 41s".
func (r *checkRun) summary() string {
	switch {
	case r == nil:
		return "not run"
	case r.Err != "":
		return r.Err
	case r.Running:
		return fmt.Sprintf("running (%d of %d done)", len(r.Results), r.Total)
	case r.passed():
		return fmt.Sprintf("%d %s passed in %s", r.Total, plural(r.Total, "check", "checks"), r.took())
	}
	return fmt.Sprintf("%s failed (%d of %d passed)", strings.Join(r.failed(), ", "), r.Total-len(r.failed()), r.Total)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// runChecks runs each check in turn in dir, telling each(result) as it goes.
// CI=true so test runners don't sit in watch mode.
func runChecks(ctx context.Context, dir string, env []string, cs []check, each func(checkResult)) {
	for _, c := range cs {
		if ctx.Err() != nil {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		out := &ringBuf{max: 32 << 10}
		cmd := shellCommand(cctx, c.Command)
		cmd.Dir = dir
		cmd.Env = append(append(os.Environ(), env...), "CI=true", "LOCALPLACE_CHECKS=1")
		cmd.Stdout, cmd.Stderr = out, out
		setProcessGroup(cmd)
		cmd.Cancel = func() error { killTree(cmd); return nil }
		start := time.Now()
		err := cmd.Run()
		r := checkResult{Name: c.Name, Took: time.Since(start).Round(10 * time.Millisecond)}
		switch {
		case cctx.Err() == context.DeadlineExceeded:
			r.TimedOut, r.Exit = true, -1
		case cmd.ProcessState != nil:
			r.Exit = cmd.ProcessState.ExitCode()
		case err != nil:
			r.Exit = -1
			out.Write([]byte(err.Error()))
		}
		cancel()
		r.OK = r.Exit == 0 && !r.TimedOut
		if !r.OK {
			r.Tail = strings.Trim(tailLines(out.tail(40), 30), "\n ")
		}
		each(r)
	}
}

// ---------- lanes ----------

func (l *lane) checkDir() string {
	if l.worktree != "" {
		return l.worktree
	}
	return l.workdir
}

// runChecks runs the lane's checks on its current code and keeps the run.
// It returns once they're done; the All lanes tab calls it in the background.
func (l *lane) runChecks() (*checkRun, error) {
	dir := l.checkDir()
	cs, err := readChecks(dir)
	if err != nil {
		return nil, err
	}
	if cs == nil {
		return nil, errNoChecks(dir, true)
	}
	sha, _ := git(dir, "rev-parse", "HEAD")
	run := &checkRun{Sha: strings.TrimSpace(sha), Dirty: l.dirty(), When: time.Now(), Total: len(cs), Running: true}
	l.mu.Lock()
	if l.checks != nil && l.checks.Running {
		l.mu.Unlock()
		return nil, fmt.Errorf("lane %s's checks are already running", l.Name)
	}
	l.checks = run
	l.mu.Unlock()
	each := func(r checkResult) {
		detail := r.Took.String()
		if r.TimedOut {
			detail = "timed out"
		} else if !r.OK {
			detail = fmt.Sprintf("exit %d", r.Exit)
			if last := strings.TrimSpace(tailLines(r.Tail, 1)); last != "" {
				detail += ", " + clip(last, 120)
			}
		}
		l.note("checks", r.Name, r.OK, r.Took, detail)
		l.mu.Lock()
		run.Results = append(run.Results, r)
		l.mu.Unlock()
	}
	if l.remote != nil { // on the lane's computer
		for _, c := range cs {
			rr := l.remote.run(l, "export CI=true LOCALPLACE_CHECKS=1; "+c.Command, checkTimeout)
			r := checkResult{Name: c.Name, Took: rr.Duration, Exit: rr.ExitCode, TimedOut: rr.TimedOut}
			r.OK = r.Exit == 0 && !r.TimedOut
			if !r.OK {
				r.Tail = strings.Trim(tailLines(rr.Output, 30), "\n ")
			}
			each(r)
		}
	} else {
		runChecks(context.Background(), dir, append(l.env, "LOCALPLACE_LANE="+l.Name), cs, each)
	}
	l.mu.Lock()
	run.Running = false
	l.mu.Unlock()
	return run, nil
}

func errNoChecks(dir string, agent bool) error {
	msg := "this project has no " + checksFile + " file yet, so there are no checks to run."
	g := guessChecks(dir)
	switch {
	case len(g) > 0 && agent:
		msg += " From its files, these look right:\n" + checksText(g) + "Ask the user before adding the file (it goes into the repo), or they can run: localplace checks init"
	case len(g) > 0:
		msg += " From its files, these look right:\n\n" + indent(checksText(g), "  ") + "\n\nAdd them with: localplace checks init"
	default:
		msg += " Add one with lines like \"test: npm test\""
	}
	return errors.New(msg)
}

// checksState is what the All lanes tab and the merge know about a lane's checks.
type checksState struct {
	Has     bool     `json:"has"`     // the lane has a checks file
	Running bool     `json:"running"` // a run is going
	Current bool     `json:"current"` // the last run is on the lane's code as it is now
	Passed  bool     `json:"passed"`  // ...and every check passed
	Summary string   `json:"summary"`
	Sha     string   `json:"sha"`
	Failed  []string `json:"failed"`
}

func (l *lane) checksState() checksState {
	dir := l.checkDir()
	_, err := os.Stat(filepath.Join(dir, checksFile))
	st := checksState{Has: err == nil, Summary: "not run"}
	l.mu.Lock()
	run := l.checks
	var cp checkRun
	if run != nil {
		cp = *run
		cp.Results = append([]checkResult(nil), run.Results...)
	}
	l.mu.Unlock()
	if run == nil {
		return st
	}
	st.Running, st.Summary, st.Sha, st.Failed = cp.Running, cp.summary(), short(cp.Sha), cp.failed()
	if !cp.Running && !cp.Dirty && cp.Err == "" {
		head, _ := git(dir, "rev-parse", "HEAD")
		st.Current = strings.TrimSpace(head) == cp.Sha && !l.dirty()
	}
	st.Passed = st.Current && cp.passed()
	if !st.Current && !cp.Running {
		st.Summary = "last run was on older code (" + cp.summary() + ")"
	}
	return st
}

// currentRun is the lane's last run if it still counts (same commit, clean).
func (l *lane) currentRun() *checkRun {
	if !l.checksState().Current {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.checks
}

// checksMessage is the merge commit / pull request lines about the checks.
func (l *lane) checksMessage() string {
	run := l.currentRun()
	if run == nil {
		if l.checksState().Has {
			return "Local checks: not run on this commit.\n"
		}
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Local checks on %s (run on the author's computer with localplace): %s\n", short(run.Sha), run.summary())
	for _, r := range run.Results {
		mark := "passed"
		if !r.OK {
			mark = "FAILED"
		}
		fmt.Fprintf(&b, "  %s: %s (%s)\n", r.Name, mark, r.Took.Round(100*time.Millisecond))
	}
	return b.String()
}

// postStatus sets the commit status localplace/checks on GitHub with the
// person's own gh. The commit must already be pushed.
func postStatus(dir string, run *checkRun) error {
	state, desc := "failure", run.summary()
	if run.passed() {
		state = "success"
	}
	desc = clip(desc+" on the author's computer", 140)
	out, err := runQuiet(dir, time.Minute, "gh", "api", "-X", "POST", "repos/{owner}/{repo}/statuses/"+run.Sha,
		"-f", "state="+state, "-f", "context="+checksContext, "-f", "description="+desc)
	if err != nil {
		msg := lastLine(out, err)
		if strings.Contains(out, "No commit found") || strings.Contains(out, "422") {
			msg = "GitHub doesn't have commit " + short(run.Sha) + " yet. Push it first"
		} else if strings.Contains(out, "no git remotes") {
			msg = "this checkout has no GitHub remote"
		}
		return fmt.Errorf("couldn't post the checks to GitHub: %s", msg)
	}
	return nil
}

// ---------- MCP ----------

func (s *mcpServer) toolLaneChecks(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Name string }](args)
	if err != nil {
		return "", err
	}
	l, err := s.laneOrErr(a.Name)
	if err != nil {
		return "", err
	}
	run, err := l.runChecks()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "lane %s checks on %s: %s\n", a.Name, short(run.Sha), run.summary())
	if run.Dirty {
		b.WriteString("The lane has uncommitted changes, so this run doesn't count for merging. Commit (lane_commit) and run them again.\n")
	}
	for _, r := range run.Results {
		st := "passed"
		if r.TimedOut {
			st = "timed out"
		} else if !r.OK {
			st = fmt.Sprintf("exit %d", r.Exit)
		}
		fmt.Fprintf(&b, "  %-20s %-10s %s\n", clip(r.Name, 20), st, r.Took)
	}
	for _, r := range run.Results {
		if !r.OK {
			fmt.Fprintf(&b, "\n--- %s (last lines) ---\n%s\n", r.Name, r.Tail)
		}
	}
	return b.String(), nil
}

// ---------- CLI ----------

func cmdChecks(args []string) {
	fs := flag.NewFlagSet("checks", flag.ExitOnError)
	post := fs.Bool("post", false, "post the result to GitHub as the commit status "+checksContext+" (needs gh, a clean checkout and the commit pushed)")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `localplace checks: run your project's checks on this computer.

Usage:
  localplace checks          run every check in `+checksFile+`
  localplace checks init     write `+checksFile+` from what the project has
  localplace checks -post    run them, then post the result to GitHub

`)
		fs.PrintDefaults()
	}
	fs.Parse(args)
	wd, _ := os.Getwd()
	root := repoRoot(wd)
	if fs.NArg() == 1 && fs.Arg(0) == "init" {
		checksInit(root)
		return
	}
	if fs.NArg() > 0 {
		fs.Usage()
		os.Exit(2)
	}
	cs, err := readChecks(root)
	if err != nil {
		fatal("%v", err)
	}
	if cs == nil {
		fatal("%v", errNoChecks(root, false))
	}
	sha, err := git(root, "rev-parse", "HEAD")
	if err != nil && *post {
		fatal("-post needs a git checkout with at least one commit")
	}
	dirtyOut, _ := git(root, "status", "--porcelain")
	dirty := strings.TrimSpace(dirtyOut) != ""
	if *post && dirty {
		fatal("there are uncommitted changes, so the result wouldn't match commit %s. Commit or stash them, then run it again", short(sha))
	}
	run := &checkRun{Sha: strings.TrimSpace(sha), Dirty: dirty, When: time.Now(), Total: len(cs)}
	where := "this computer"
	if run.Sha != "" {
		where = "commit " + short(run.Sha)
		if dirty {
			where += " + uncommitted changes"
		}
	}
	fmt.Printf("Running %d %s on %s\n\n", len(cs), plural(len(cs), "check", "checks"), where)
	var mu sync.Mutex
	runChecks(context.Background(), root, nil, cs, func(r checkResult) {
		mu.Lock()
		defer mu.Unlock()
		run.Results = append(run.Results, r)
		mark := "✓"
		if !r.OK {
			mark = "✗"
		}
		st := r.Took.Round(100 * time.Millisecond).String()
		if r.TimedOut {
			st = "timed out"
		} else if !r.OK {
			st = fmt.Sprintf("exit %d, %s", r.Exit, st)
		}
		fmt.Printf("  %s %-20s %s\n", mark, r.Name, st)
		if !r.OK {
			fmt.Printf("\n%s\n\n", indent(r.Tail, "    │ "))
		}
	})
	fmt.Printf("\n%s.\n", upperFirst(run.summary()))
	if *post {
		if err := postStatus(root, run); err != nil {
			warn("%v", err)
			os.Exit(1)
		}
		fmt.Printf("Posted to GitHub as %s on %s.\n", checksContext, short(run.Sha))
	}
	if !run.passed() {
		os.Exit(1)
	}
}

func checksInit(root string) {
	p := filepath.Join(root, checksFile)
	if _, err := os.Stat(p); err == nil {
		fatal("%s already exists. Edit it to change the checks", checksFile)
	}
	g := guessChecks(root)
	if len(g) == 0 {
		fatal("couldn't tell what to check from this project's files. Create %s with lines like \"test: npm test\"", checksFile)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(p, []byte(checksText(g)), 0o644); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("Wrote %s:\n\n%s\nRun them with: localplace checks\n", checksFile, indent(checksText(g), "  "))
}

func indent(s, pre string) string {
	return pre + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n"+pre)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
