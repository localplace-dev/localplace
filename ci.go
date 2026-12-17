package main

// lane_ci: GitHub's checks for a lane's branch, read with the user's own gh
// (read only: it never pushes or reruns anything). Results land in the
// lane's test record as "ci" steps.

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type ciRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HeadSha    string `json:"headSha"`
	URL        string `json:"url"`
}

func (s *mcpServer) toolLaneCI(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Name string }](args)
	if err != nil {
		return "", err
	}
	l, err := s.laneOrErr(a.Name)
	if err != nil {
		return "", err
	}
	if l.Branch == "" || l.worktree == "" {
		return "", fmt.Errorf("lane %s isn't on a branch of its own (start it with branch), so there's no CI to read", a.Name)
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return "", fmt.Errorf("lane_ci reads GitHub's checks with the GitHub CLI (gh), which isn't installed here")
	}
	head, _ := git(l.worktree, "rev-parse", "HEAD")
	head = strings.TrimSpace(head)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, gh, "run", "list", "--branch", l.Branch, "--limit", "10",
		"--json", "name,status,conclusion,headSha,url")
	c.Dir = l.worktree
	out, err := c.Output()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return "", fmt.Errorf("gh couldn't read the checks: %s", clip(msg, 300))
	}
	var runs []ciRun
	if err := json.Unmarshal(out, &runs); err != nil {
		return "", fmt.Errorf("gh gave something unexpected: %v", err)
	}
	var mine []ciRun
	for _, r := range runs {
		if r.HeadSha == head {
			mine = append(mine, r)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CI for lane %s (branch %s, commit %s):\n", a.Name, l.Branch, clip(head, 7))
	if len(mine) == 0 {
		if len(runs) > 0 {
			fmt.Fprintf(&b, "No checks have run on this commit yet. The branch's newest runs are on older commits (newest: %s %s).\n", runs[0].Name, orDash(runs[0].Conclusion, runs[0].Status))
		} else {
			b.WriteString("No checks found for this branch. Has it been pushed? Push only when the user agrees (git push -u origin " + l.Branch + ").\n")
		}
		return b.String(), nil
	}
	pending := 0
	for _, r := range mine {
		state := orDash(r.Conclusion, r.Status)
		if r.Status != "completed" {
			pending++
		} else {
			l.note("ci", r.Name, r.Conclusion == "success" || r.Conclusion == "skipped" || r.Conclusion == "neutral", 0, state)
		}
		fmt.Fprintf(&b, "  %-28s %-12s %s\n", clip(r.Name, 28), state, r.URL)
	}
	if pending > 0 {
		fmt.Fprintf(&b, "%d still running: check again in a minute or two.\n", pending)
	}
	return b.String(), nil
}

func orDash(a, b string) string {
	if a != "" {
		return a
	}
	if b != "" {
		return b
	}
	return "-"
}
