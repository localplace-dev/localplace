package main

// The test record: everything tried and tested in a lane, step by step, so
// an agent (or a person) can see the evidence for each version before it
// goes to a branch and up. It lives in memory only: when the lane stops, its
// record is gone. Nothing here is written to disk or sent anywhere, unless the
// agent asks lane_commit to put a short summary in the commit message.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const maxRecord = 300

type iteration struct {
	N      int           `json:"n"`
	When   time.Time     `json:"when"`
	Kind   string        `json:"kind"` // run, look, check, note, commit
	What   string        `json:"what"`
	OK     bool          `json:"ok"`
	Took   time.Duration `json:"took"`
	Detail string        `json:"detail"`
	Rev    string        `json:"rev"`  // the code it was tested on: commit, + "*" if edited since
	By     string        `json:"by"`   // "you" (the host, from the panel), "agent", or a co-tester's label
	Device string        `json:"-"`    // a co-tester\'s device id (votes count once per device)
	Shot   bool          `json:"shot"` // a look with a screenshot kept in memory
}

// Kinds that are tests (the rest are words and decisions).
func isTest(kind string) bool {
	return kind == "run" || kind == "look" || kind == "check" || kind == "ci" || kind == "act" || kind == "checks"
}

const maxShots = 20 // screenshots kept per lane

// note adds a step to the lane's record and returns its number.
func (l *lane) note(kind, what string, ok bool, took time.Duration, detail string) int {
	return l.add(iteration{Kind: kind, What: what, OK: ok, Took: took, Detail: detail})
}

func (l *lane) add(it iteration) int {
	rev := ""
	if l.worktree != "" {
		rev, _ = git(l.worktree, "rev-parse", "--short", "HEAD")
		if l.dirty() {
			rev += "*"
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	it.N, it.When, it.Rev = l.seq, time.Now(), rev
	l.rec = append(l.rec, it)
	if len(l.rec) > maxRecord {
		l.rec = l.rec[len(l.rec)-maxRecord:]
	}
	return it.N
}

// keepShot keeps the screenshot a look step saw (memory only, the last few).
func (l *lane) keepShot(n int, png []byte) {
	if len(png) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.shots == nil {
		l.shots = map[int][]byte{}
	}
	l.shots[n] = png
	for len(l.shots) > maxShots {
		oldest := n
		for k := range l.shots {
			oldest = min(oldest, k)
		}
		delete(l.shots, oldest)
	}
	for i := range l.rec {
		if l.rec[i].N == n {
			l.rec[i].Shot = true
		}
	}
}

func (l *lane) shot(n int) []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.shots[n]
}

// tally counts co-testers' latest vote per device: picked and needs work.
func (l *lane) tally() (picked, needsWork int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	last := map[string]string{}
	for _, it := range l.rec {
		if it.Kind == "vote" {
			last[it.Device] = it.What
		}
	}
	for _, v := range last {
		if v == "picked" {
			picked++
		} else {
			needsWork++
		}
	}
	return
}

func tallyText(picked, needsWork int) string {
	if picked+needsWork == 0 {
		return ""
	}
	return fmt.Sprintf("%d picked · %d needs work", picked, needsWork)
}

// inviteLink pairs a co-tester with this lane and opens the co-test page.
func (l *lane) inviteLink() string {
	if l.share == nil {
		return ""
	}
	link := l.share.links()[0] // http://ip:port/?pp=SECRET
	if i := strings.Index(link, "/?"); i > 0 {
		return link[:i] + cotestPath + link[i+1:]
	}
	return strings.TrimSuffix(link, "/") + cotestPath
}

// verdict is what the host decided about this lane in the panel, if anything.
func (l *lane) verdict() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.rec) - 1; i >= 0; i-- {
		if l.rec[i].Kind == "verdict" {
			return l.rec[i].What
		}
	}
	return ""
}

func (l *lane) record() []iteration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]iteration(nil), l.rec...)
}

func (it iteration) line() string {
	mark := "ok  "
	if !it.OK {
		mark = "FAIL"
	}
	if !isTest(it.Kind) {
		mark = "    "
	}
	s := fmt.Sprintf("#%-3d %s %-6s %s", it.N, mark, it.Kind, it.What)
	if it.Took > 0 {
		s += " (" + it.Took.Round(10*time.Millisecond).String() + ")"
	}
	if it.Detail != "" {
		s += ": " + it.Detail
	}
	if it.Rev != "" {
		s += "  @" + it.Rev
	}
	return s
}

// latest returns the last step of each kind+what, in order: "where things
// stand now" for every test that was ever run.
func latest(rec []iteration) []iteration {
	last := map[string]int{}
	var keys []string
	for i, it := range rec {
		if !isTest(it.Kind) {
			continue
		}
		k := it.Kind + " " + it.What
		if _, ok := last[k]; !ok {
			keys = append(keys, k)
		}
		last[k] = i
	}
	out := make([]iteration, 0, len(keys))
	for _, k := range keys {
		out = append(out, rec[last[k]])
	}
	return out
}

// diffSize is the lane's change against where it started, e.g. "3 files, +40 -2".
func (l *lane) diffSize() string {
	if l.worktree == "" || l.base == "" {
		return ""
	}
	git(l.worktree, "add", "-A", "-N")
	out, err := git(l.worktree, "diff", "--numstat", l.base)
	if err != nil {
		return ""
	}
	files, add, del := 0, 0, 0
	for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
		var x, y int
		if f := strings.Fields(ln); len(f) >= 3 {
			files++
			fmt.Sscan(f[0], &x) // "-" for binary files: stays 0
			fmt.Sscan(f[1], &y)
			add, del = add+x, del+y
		}
	}
	if files == 0 {
		return "no changes"
	}
	unit := "files"
	if files == 1 {
		unit = "file"
	}
	return fmt.Sprintf("%d %s, +%d -%d", files, unit, add, del)
}

func (s *mcpServer) toolLaneNote(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Name, Text string }](args)
	if err != nil {
		return "", err
	}
	l, err := s.laneOrErr(a.Name)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Text) == "" {
		return "", fmt.Errorf("text is required")
	}
	l.add(iteration{Kind: "note", What: strings.TrimSpace(a.Text), OK: true, By: "agent"})
	return "Noted in lane " + a.Name + ".", nil
}

func (s *mcpServer) toolLaneReport(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		Name string
		All  bool
	}](args)
	if err != nil {
		return "", err
	}
	l, err := s.laneOrErr(a.Name)
	if err != nil {
		return "", err
	}
	rec := l.record()
	var b strings.Builder
	fmt.Fprintf(&b, "Lane %s", l.Name)
	if l.Branch != "" {
		fmt.Fprintf(&b, " (branch %s, %s)", l.Branch, l.diffSize())
	}
	fmt.Fprintf(&b, ": %d steps recorded\n", len(rec))
	if len(rec) == 0 {
		b.WriteString("Nothing tested yet: lane_run, look and check record here.\n")
		return b.String(), nil
	}
	b.WriteString("\nWhere it stands (latest of each test):\n")
	for _, it := range latest(rec) {
		b.WriteString("  " + it.line() + "\n")
	}
	var notes []string
	for _, it := range rec {
		switch it.Kind {
		case "note":
			who := "agent"
			switch {
			case it.By == "you":
				who = "the user"
			case it.Device != "":
				who = "co-tester " + it.By + " (feedback)"
			}
			notes = append(notes, fmt.Sprintf("  #%d %s: %s", it.N, who, it.What))
		case "vote":
			notes = append(notes, fmt.Sprintf("  #%d co-tester %s voted: %s", it.N, it.By, it.What))
		case "verdict":
			notes = append(notes, fmt.Sprintf("  #%d the user marked this lane: %s", it.N, it.What))
		}
	}
	if len(notes) > 0 {
		b.WriteString("\nNotes:\n" + strings.Join(notes, "\n") + "\n")
	}
	if a.All {
		b.WriteString("\nEvery step:\n")
		for _, it := range rec {
			b.WriteString("  " + it.line() + "\n")
		}
	} else if len(rec) > len(latest(rec)) {
		fmt.Fprintf(&b, "\n(%d earlier steps; all: true lists every one)\n", len(rec)-len(latest(rec)))
	}
	b.WriteString("\nThis record is kept in memory and is gone when the lane stops.")
	return b.String(), nil
}

func (s *mcpServer) toolLanesReport(json.RawMessage) (string, error) {
	ls := s.lab.laneList()
	if len(ls) == 0 {
		return "No lanes running.", nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-16s %6s %7s %7s  %-22s %s\n", "lane", "steps", "passing", "failing", "change", "user")
	for _, l := range ls {
		rec := l.record()
		pass, fail := 0, 0
		for _, it := range latest(rec) {
			if it.OK {
				pass++
			} else {
				fail++
			}
		}
		user := l.verdict()
		if t := tallyText(l.tally()); t != "" {
			if user == "" {
				user = "votes: " + t
			} else {
				user += ", votes: " + t
			}
		}
		if user == "" {
			user = "-"
		}
		fmt.Fprintf(&b, "%-16s %6d %7d %7d  %-22s %s\n", l.Name, len(rec), pass, fail, l.diffSize(), user)
	}
	b.WriteString("\nFailing tests now:\n")
	any := false
	for _, l := range ls {
		for _, it := range latest(l.record()) {
			if !it.OK {
				fmt.Fprintf(&b, "  %s %s\n", l.Name, it.line())
				any = true
			}
		}
	}
	if !any {
		b.WriteString("  none\n")
	}
	b.WriteString("\nlane_report NAME shows one lane's evidence and notes.")
	return b.String(), nil
}

// commitSummary is the short "tested" block lane_commit can add to a commit
// message when the agent asks for it.
func (l *lane) commitSummary() string {
	lat := latest(l.record())
	if len(lat) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Tested in localplace:\n")
	for _, it := range lat {
		mark := "pass"
		if !it.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "- %s %s: %s", it.Kind, it.What, mark)
		if it.Detail != "" && !it.OK {
			fmt.Fprintf(&b, " (%s)", it.Detail)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
