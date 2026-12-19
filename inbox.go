package main

// The inbox: versions an agent says are ready for the person to try, and
// what the person decided about each. An agent marks a version ready with
// lane_ready (what changed, what to try); the localplace app lists it under
// Inbox until the person picks it or says it needs work. Each decision, with
// its reason, goes into the project's decisions file (.localplace/decisions.md,
// the same file decide writes and brief reads), so the next agent session
// knows what was picked, what was rejected and why.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type readyInfo struct {
	Summary string `json:"summary"`
	Try     string `json:"try"`
	When    int64  `json:"when"` // unix ms
	Rev     string `json:"rev"`
	Shot    string `json:"shot,omitempty"` // the newest screenshot, for the app
}

// readyNow is the agent's latest "ready to try", if the person hasn't
// decided anything about the version since.
func (l *lane) readyNow() *readyInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.rec) - 1; i >= 0; i-- {
		switch it := l.rec[i]; it.Kind {
		case "verdict":
			return nil
		case "ready":
			return &readyInfo{Summary: it.What, Try: it.Detail, When: it.When.UnixMilli(), Rev: it.Rev}
		}
	}
	return nil
}

// root is the project the lane belongs to: where its decisions are kept.
func (l *lane) root() string {
	if l.repo != "" {
		return l.repo
	}
	return repoRoot(l.workdir)
}

// appendDecision adds one line to a project's decisions file.
func appendDecision(root, text string) (string, error) {
	path := filepath.Join(root, decisionsFile)
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "- %s: %s\n", time.Now().Format("2006-01-02"), strings.Join(strings.Fields(text), " "))
	return path, err
}

// decide records the person's call on a version: in the lane's record, in
// the project's decisions, and for the agent's next reply.
func (b *lab) decide(l *lane, picked bool, why string) {
	why = cleanText(why, 500)
	what, kind := "picked", "Picked"
	if !picked {
		what, kind = "needs work", "Needs work"
	}
	l.add(iteration{Kind: "verdict", What: what, OK: picked, By: "you", Detail: why})
	line := kind + ": version " + l.Name
	if l.Branch != "" {
		line += " (" + l.Branch + ")"
	}
	if r := l.lastReady(); r != "" {
		line += ", " + strings.TrimSuffix(r, ".")
	}
	if why != "" {
		line += ". Why: " + why
	}
	appendDecision(l.root(), line)
	os.Remove(versionPath(versionID(l.root(), l.Name))) // the agent hears it now: nothing to keep for later
	os.Remove(versionPath(versionID(l.root(), l.Name)) + ".png")
	dropReviews(versionID(l.root(), l.Name))
	l.mu.Lock()
	askID := l.ask
	l.mu.Unlock()
	askVersionDecided(askID, l.Name, picked)
	msg := fmt.Sprintf("picked lane %s as the version to keep", l.Name)
	if !picked {
		msg = fmt.Sprintf("marked lane %s as needs work", l.Name)
	}
	if why != "" {
		msg += fmt.Sprintf(": %q", why)
	}
	b.tell(msg)
}

// lastReady is the summary the agent gave when it last marked the lane ready.
func (l *lane) lastReady() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.rec) - 1; i >= 0; i-- {
		if l.rec[i].Kind == "ready" {
			return l.rec[i].What
		}
	}
	return ""
}

func (s *mcpServer) toolLaneReady(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		Name, Summary, Try, Ask string
		Rules                   []string
	}](args)
	if err != nil {
		return "", err
	}
	l, err := s.laneOrErr(a.Name)
	if err != nil {
		return "", err
	}
	summary, try := cleanText(a.Summary, 300), cleanText(a.Try, 500)
	if summary == "" {
		return "", fmt.Errorf("summary is required: what this version changes, in a sentence")
	}
	if a.Ask != "" {
		if _, err := updateAsk(a.Ask, func(k *askItem) error {
			for _, v := range k.Versions {
				if v == l.Name {
					return nil
				}
			}
			k.Versions = append(k.Versions, l.Name)
			if k.Status == "open" {
				k.Status, k.Taken = "taken", time.Now().UnixMilli()
			}
			return nil
		}); err != nil {
			return "", err
		}
		l.mu.Lock()
		l.ask = a.Ask
		l.mu.Unlock()
	}
	checks := []string{}
	for _, r := range a.Rules {
		if r = cleanText(r, 300); r != "" && len(checks) < 30 {
			checks = append(checks, r)
		}
	}
	l.mu.Lock()
	l.ruleChecks = checks
	l.mu.Unlock()
	l.add(iteration{Kind: "ready", What: summary, Detail: try, OK: true, By: "agent"})
	out := "Lane " + a.Name + " is in the person's inbox in the localplace app, ready to try. " +
		"Their pick or \"needs work\" (with why) comes back to you in a later reply and goes into " + decisionsFile + "."
	if n := len(readRules(l.root())); n > 0 && len(checks) == 0 {
		out += fmt.Sprintf(" The project has %d rules (see rules) and you didn't say how this version meets them: call lane_ready again with rules.", n)
	}
	v, err := l.save()
	switch {
	case err != nil:
		out += " It leaves the inbox when this session ends: only lanes started with branch are kept after it."
	case v.Dirty:
		out += " It has uncommitted changes: commit them (lane_commit) so they're in the version kept after this session."
	default:
		out += " It stays in the inbox after this session ends (branch " + v.Branch + " at " + v.Commit + ")."
	}
	return out, nil
}

// projectDecisions is what the app's inbox shows under Decided: the newest
// lines of each project's decisions file, newest first.
type projectDecisions struct {
	Project string   `json:"project"`
	Path    string   `json:"path"`
	Lines   []string `json:"lines"`
}

func inboxDecisions(dirs []string) []projectDecisions {
	out := []projectDecisions{}
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		root := d // a lane's root is already the project's; an agent's folder may be deeper
		if _, err := os.Stat(filepath.Join(d, decisionsFile)); err != nil {
			root = repoRoot(d)
		}
		if seen[root] {
			continue
		}
		seen[root] = true
		text := decisions(root)
		if text == "" {
			continue
		}
		lines := []string{}
		all := strings.Split(strings.TrimSpace(text), "\n")
		for i := len(all) - 1; i >= 0 && len(lines) < 12; i-- {
			if s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(all[i]), "- ")); s != "" {
				lines = append(lines, s)
			}
		}
		out = append(out, projectDecisions{Project: filepath.Base(root), Path: filepath.Join(root, decisionsFile), Lines: lines})
	}
	return out
}
