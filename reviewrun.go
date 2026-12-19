package main

// Reviewer runs: with the setting on, when a version lands in your inbox
// the localplace app starts a fresh agent session in that project to review
// it before you do: read the change, run it if it can, check it against your
// rules, and leave a review (looks good, or a concern) on the card. Same
// agent choice and limits as asks (two runs at once, two hours each). It's
// a new session, so it isn't the one that built the version, and its review
// is labelled as the reviewer's. One review run per commit: a version sent
// back and made ready again gets a new one.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type reviewRun struct {
	Run    askRun `json:"run"`
	Commit string `json:"commit"`
	Root   string `json:"root"`
	Name   string `json:"name"`
}

func reviewRunPath(versionID string) string {
	return filepath.Join(configDir(), "review-runs", versionID+".json")
}

func reviewLogPath(versionID string) string {
	return filepath.Join(configDir(), "review-runs", versionID+".log")
}

func loadReviewRun(versionID string) *reviewRun {
	b, err := os.ReadFile(reviewRunPath(versionID))
	if err != nil {
		return nil
	}
	var r reviewRun
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

func saveReviewRun(versionID string, r *reviewRun) {
	askMu.Lock()
	defer askMu.Unlock()
	os.MkdirAll(filepath.Dir(reviewRunPath(versionID)), 0o700)
	b, _ := json.MarshalIndent(r, "", "  ")
	os.WriteFile(reviewRunPath(versionID), b, 0o600)
}

func dropReviewRun(versionID string) {
	os.Remove(reviewRunPath(versionID))
	os.Remove(reviewLogPath(versionID))
}

// endStaleReviewRuns marks runs from before localplace last quit as over.
func endStaleReviewRuns() {
	files, _ := filepath.Glob(filepath.Join(configDir(), "review-runs", "*.json"))
	for _, f := range files {
		id := filepath.Base(f[:len(f)-len(".json")])
		if r := loadReviewRun(id); r != nil && r.Run.Ended == 0 {
			r.Run.Ended, r.Run.Exit = time.Now().UnixMilli(), "stopped when localplace quit"
			saveReviewRun(id, r)
		}
	}
}

// allWaiting is every version waiting for you, in any project.
func allWaiting() []waitingVersion {
	seen := map[string]bool{}
	out := []waitingVersion{}
	for _, a := range agents() {
		for _, l := range a.Lanes {
			if l.Ready == nil || l.Root == "" || l.Branch == "" {
				continue
			}
			id := versionID(l.Root, l.Name)
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, waitingVersion{ID: id, Root: l.Root, Name: l.Name, Branch: l.Branch, Summary: l.Ready.Summary, Try: l.Ready.Try})
		}
	}
	for _, v := range savedVersions() {
		if v.Verdict != "" || seen[v.ID] {
			continue
		}
		seen[v.ID] = true
		out = append(out, waitingVersion{ID: v.ID, Root: v.Root, Name: v.Name, Branch: v.Branch, Summary: v.Ready.Summary, Try: v.Ready.Try})
	}
	return out
}

func reviewPrompt(w waitingVersion) string {
	return fmt.Sprintf(`The localplace app started you to review a version before the user sees it. You are a reviewer, not its builder: another agent session built it. The user isn't watching.

Project: %s. Version %q on branch %s: %s
What to try: %s

Use the localplace tools. Call rules (the user's rules for this project) and versions (it lists this version and any reviews). Read the change: start a read-only lane with lane_start, ref %q and no branch, and use lane_run there for git (git diff, git log) and the project's tests. If you can tell how the app starts, run it in that lane and check the page with look or act. Then call version_review once with name %q, verdict "good" or "concern", and notes: what you checked and what you found, in plain words, under 120 words. A concern says what is wrong and why it matters (a bug, a broken rule, a risk the user should look at), not style.

Don't edit files, commit, merge, push, call lane_ready or ask_take, or sign in to anything. Stop after version_review.`, filepath.Base(w.Root), w.Name, w.Branch, w.Summary, orNone(w.Try), w.Branch, w.Name)
}

func orNone(s string) string {
	if s == "" {
		return "(not given)"
	}
	return s
}

// startReview starts a reviewer for the waiting version now.
func (r *askRunner) startReview(w waitingVersion) error {
	commit, err := git(w.Root, "rev-parse", "--short", "refs/heads/"+w.Branch)
	if err != nil {
		return fmt.Errorf("can't find branch %s", w.Branch)
	}
	rec := &reviewRun{Commit: commit, Root: w.Root, Name: w.Name}
	return r.launch("review:"+w.ID, reviewLogPath(w.ID), w.Root,
		func() (*exec.Cmd, string, error) {
			return agentCommand(reviewPrompt(w), w.Root, loadRunner(), "LOCALPLACE_ROLE=reviewer")
		},
		func(run *askRun) { rec.Run = *run; saveReviewRun(w.ID, rec) },
		func(how string) {
			if how == "finished" {
				reviewed := false
				for _, rv := range loadReviews(w.ID) {
					reviewed = reviewed || rv.Commit == commit
				}
				if !reviewed {
					how = "finished without leaving a review"
				}
			}
			if cur := loadReviewRun(w.ID); cur != nil { // gone if you decided meanwhile
				cur.Run.Ended, cur.Run.Exit = time.Now().UnixMilli(), how
				saveReviewRun(w.ID, cur)
			}
		})
}

// reviewTick starts reviewers for waiting versions that haven't had one
// for their current commit, while the setting is on.
func (r *askRunner) reviewTick() {
	if !loadRunner().Review {
		return
	}
	for _, w := range allWaiting() {
		if r.running("review:" + w.ID) {
			continue
		}
		commit, err := git(w.Root, "rev-parse", "--short", "refs/heads/"+w.Branch)
		if err != nil {
			continue
		}
		if rr := loadReviewRun(w.ID); rr != nil && rr.Commit == commit {
			continue
		}
		done := false
		for _, rv := range loadReviews(w.ID) {
			done = done || rv.Commit == commit
		}
		if done {
			continue // an agent already reviewed this commit
		}
		if err := r.startReview(w); err != nil {
			saveReviewRun(w.ID, &reviewRun{Commit: commit, Root: w.Root, Name: w.Name,
				Run: askRun{Started: time.Now().UnixMilli(), Ended: time.Now().UnixMilli(), Exit: "couldn't start: " + err.Error()}})
		}
	}
}

// reviewInfo is what the app shows on a card about its reviewer run.
type reviewInfo struct {
	By      string `json:"by"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended,omitempty"`
	Exit    string `json:"exit,omitempty"`
	Running bool   `json:"running"`
}

func reviewRunsFor() map[string]reviewInfo {
	out := map[string]reviewInfo{}
	files, _ := filepath.Glob(filepath.Join(configDir(), "review-runs", "*.json"))
	for _, f := range files {
		id := filepath.Base(f[:len(f)-len(".json")])
		if rr := loadReviewRun(id); rr != nil {
			out[id] = reviewInfo{By: rr.Run.By, Started: rr.Run.Started, Ended: rr.Run.Ended, Exit: rr.Run.Exit, Running: asker.running("review:" + id)}
		}
	}
	return out
}

// reviewLog is the end of a reviewer run's log, for the app.
func reviewLog(versionID string) (string, error) {
	if !validVersionID(versionID) {
		return "", fmt.Errorf("no such version")
	}
	b, err := os.ReadFile(reviewLogPath(versionID))
	if err != nil {
		return "", fmt.Errorf("no log for that review")
	}
	if len(b) > 64<<10 {
		b = b[len(b)-64<<10:]
	}
	return string(b), nil
}
