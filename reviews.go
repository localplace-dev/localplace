package main

// Reviews: agents check each other's versions before you do. Any agent
// working in a project can list the versions waiting there (versions),
// whoever built them, read or run them, and leave a review: looks good, or
// a concern with what and why. The inbox card shows reviews, so you start
// from where two agents disagree, not from scratch. An agent can't review
// its own version. Reviews go when you decide.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type review struct {
	By      string `json:"by"`
	Verdict string `json:"verdict"` // good or concern
	Notes   string `json:"notes"`
	Commit  string `json:"commit"`
	At      int64  `json:"at"`
}

func reviewsPath(versionID string) string {
	return filepath.Join(configDir(), "reviews", versionID+".json")
}

func loadReviews(versionID string) []review {
	var r []review
	b, _ := os.ReadFile(reviewsPath(versionID))
	json.Unmarshal(b, &r)
	return r
}

func addReview(versionID string, rv review) error {
	askMu.Lock()
	defer askMu.Unlock()
	r := loadReviews(versionID)
	out := r[:0]
	for _, x := range r { // one review per reviewer: the newest
		if x.By != rv.By {
			out = append(out, x)
		}
	}
	out = append(out, rv)
	os.MkdirAll(filepath.Dir(reviewsPath(versionID)), 0o700)
	b, _ := json.MarshalIndent(out, "", "  ")
	return os.WriteFile(reviewsPath(versionID), b, 0o600)
}

func dropReviews(versionID string) {
	os.Remove(reviewsPath(versionID))
	asker.stop("review:" + versionID)
	dropReviewRun(versionID)
}

// waitingVersion is a ready version in one of this session's projects.
type waitingVersion struct {
	ID, Root, Name, Branch, Summary, Try string
	Mine                                 bool
}

func (s *mcpServer) waiting() []waitingVersion {
	in := map[string]bool{}
	for _, r := range s.roots() {
		in[filepath.Clean(r)] = true
	}
	mine := map[string]bool{}
	for _, l := range s.lab.laneList() {
		mine[versionID(l.root(), l.Name)] = true
	}
	seen := map[string]bool{}
	out := []waitingVersion{}
	for _, a := range agents() {
		for _, l := range a.Lanes {
			if l.Ready == nil || l.Root == "" || !in[filepath.Clean(l.Root)] {
				continue
			}
			id := versionID(l.Root, l.Name)
			seen[id] = true
			out = append(out, waitingVersion{ID: id, Root: l.Root, Name: l.Name, Branch: l.Branch, Summary: l.Ready.Summary, Try: l.Ready.Try, Mine: mine[id]})
		}
	}
	for _, v := range savedVersions() {
		if v.Verdict != "" || seen[v.ID] || !in[filepath.Clean(v.Root)] {
			continue
		}
		out = append(out, waitingVersion{ID: v.ID, Root: v.Root, Name: v.Name, Branch: v.Branch, Summary: v.Ready.Summary, Try: v.Ready.Try, Mine: mine[v.ID]})
	}
	return out
}

func (s *mcpServer) toolVersions(json.RawMessage) (string, error) {
	ws := s.waiting()
	if len(ws) == 0 {
		return "No versions are waiting for the user in this project.", nil
	}
	var b strings.Builder
	for _, w := range ws {
		who := "another agent's"
		if w.Mine {
			who = "yours"
		}
		fmt.Fprintf(&b, "%s (%s, branch %s, %s): %s\n", w.Name, filepath.Base(w.Root), w.Branch, who, w.Summary)
		if w.Try != "" {
			fmt.Fprintf(&b, "  try: %s\n", w.Try)
		}
		for _, r := range loadReviews(w.ID) {
			fmt.Fprintf(&b, "  reviewed by %s: %s %s\n", r.By, r.Verdict, r.Notes)
		}
	}
	b.WriteString("\nTo review another agent's version: read its diff (git diff <base>...<branch> in the project) or run it with lane_start ref: <branch> (no branch: read only), check it against the rules, then version_review.")
	return b.String(), nil
}

func (s *mcpServer) toolVersionReview(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Name, Verdict, Notes string }](args)
	if err != nil {
		return "", err
	}
	verdict := strings.ToLower(strings.TrimSpace(a.Verdict))
	if verdict != "good" && verdict != "concern" {
		return "", errors.New(`verdict is "good" or "concern"`)
	}
	notes := cleanText(a.Notes, 1000)
	if notes == "" {
		return "", errors.New("notes are required: what you checked and what you found")
	}
	for _, w := range s.waiting() {
		if w.Name != a.Name {
			continue
		}
		if w.Mine {
			return "", errors.New("that's your own version: another agent reviews it")
		}
		commit, _ := git(w.Root, "rev-parse", "--short", "refs/heads/"+w.Branch)
		if err := addReview(w.ID, review{By: s.clientName(), Verdict: verdict, Notes: notes, Commit: commit, At: time.Now().UnixMilli()}); err != nil {
			return "", err
		}
		return "Review added; the user sees it on the version's inbox card.", nil
	}
	return "", fmt.Errorf("no version %q is waiting in this project (see versions)", a.Name)
}
