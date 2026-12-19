package main

// brief: the whole project in a couple of thousand tokens, so a fresh agent
// session (or a person) can pick up without re-reading a long history.
//
// It covers every lane (where it stands, what failed, the newest notes and
// picks from the agent, the user and co-testers) and the project's decisions:
// .localplace/decisions.md in the repo, written by the decide tool. That file
// is the user's, in their repo, readable and editable like any other.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	subcommands["brief"] = func([]string) { fmt.Print(briefFromAgents()) }
}

const decisionsFile = ".localplace/decisions.md"

// repoRoot is the top of the git checkout that holds dir, or dir itself.
func repoRoot(dir string) string {
	if out, err := git(dir, "rev-parse", "--show-toplevel"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	return dir
}

// decisions reads the project's decisions file (last 40 lines).
func decisions(root string) string {
	b, err := os.ReadFile(filepath.Join(root, decisionsFile))
	if err != nil {
		return ""
	}
	return tailLines(strings.TrimSpace(string(b)), 40)
}

func (s *mcpServer) toolDecide(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Text, Dir string }](args)
	if err != nil {
		return "", err
	}
	text := cleanText(a.Text, 500)
	if text == "" {
		return "", fmt.Errorf("text is required: one decision, in a sentence")
	}
	dir := a.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	path, err := appendDecision(repoRoot(dir), text)
	if err != nil {
		return "", err
	}
	return "Recorded in " + path + " (part of the project: commit it if you want it kept).", nil
}

// briefText writes the brief for a set of lanes.
func briefText(lanes []dashLane, roots []string) string {
	var b strings.Builder
	b.WriteString("localplace brief\n")
	seen := map[string]bool{}
	for _, root := range roots {
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		if rs := readRules(root); len(rs) > 0 {
			fmt.Fprintf(&b, "\nThe user's rules (%s): check every version against each:\n", filepath.Join(root, rulesFile))
			for i, r := range rs {
				fmt.Fprintf(&b, "  %d. %s\n", i+1, r)
			}
		}
		if d := decisions(root); d != "" {
			fmt.Fprintf(&b, "\nDecisions (%s):\n%s\n", filepath.Join(root, decisionsFile), d)
		}
	}
	if len(lanes) == 0 {
		b.WriteString("\nNo lanes running.\n")
		return b.String()
	}
	b.WriteString("\nLanes:\n")
	for _, l := range lanes {
		state := "not tested"
		if l.Pass+l.Fail > 0 {
			state = fmt.Sprintf("%d passing, %d failing", l.Pass, l.Fail)
		}
		fmt.Fprintf(&b, "\n%s", l.Name)
		if l.Branch != "" {
			fmt.Fprintf(&b, " (branch %s)", l.Branch)
		}
		fmt.Fprintf(&b, ": %s; %s", state, l.Change)
		if l.Tally != "" {
			fmt.Fprintf(&b, "; co-testers: %s", l.Tally)
		}
		b.WriteString("\n")
		// Newest first: failing tests, then words (notes, picks), a few each.
		fails, words := 0, 0
		for _, it := range l.Record {
			kind, _ := it["kind"].(string)
			ok, _ := it["ok"].(bool)
			what, _ := it["what"].(string)
			detail, _ := it["detail"].(string)
			by, _ := it["by"].(string)
			switch {
			case isTest(kind) && !ok && fails < 3:
				fails++
				fmt.Fprintf(&b, "  FAIL %s %s: %s\n", kind, clip(what, 60), clip(detail, 140))
			case (kind == "note" || kind == "verdict" || kind == "vote") && words < 4:
				words++
				who := by
				switch {
				case by == "you":
					who = "user"
				case strings.HasPrefix(by, "team:"):
					who = "co-tester " + strings.TrimPrefix(by, "team:")
				}
				if kind != "note" {
					what = "marked: " + what
				}
				fmt.Fprintf(&b, "  %s: %s\n", who, clip(what, 200))
			}
		}
	}
	return b.String()
}

func (s *mcpServer) toolBrief(json.RawMessage) (string, error) {
	w, err := s.lab.workspace()
	if err != nil {
		return "", err
	}
	lanes := w.dashLanes()
	var roots []string
	for _, l := range s.lab.laneList() {
		roots = append(roots, repoRoot(l.Dir))
	}
	if dir, err := os.Getwd(); err == nil {
		roots = append(roots, repoRoot(dir))
	}
	return briefText(lanes, roots), nil
}

// briefFromAgents is `localplace brief` in a terminal: every running agent
// session's lanes, as the dashboard sees them.
func briefFromAgents() string {
	var lanes []dashLane
	var roots []string
	for _, a := range agents() {
		lanes = append(lanes, a.Lanes...)
		roots = append(roots, repoRoot(a.Dir))
	}
	if dir, err := os.Getwd(); err == nil {
		roots = append(roots, repoRoot(dir))
	}
	return briefText(lanes, roots)
}
