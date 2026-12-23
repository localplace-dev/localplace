package main

// Asks: what the person wants, typed into the localplace app. The front of
// the loop the inbox closes: you ask, an agent takes it and builds versions,
// they land in your inbox (lane_ready with the ask), you pick one, and the
// ask is done.
//
// An ask belongs to a project (a repo). Agent sessions working in that
// project hear new asks at the end of their next tool reply (MCP gives a
// server no way to speak first), or list them with the asks tool. Saved in
// configDir()/asks, one small JSON file per ask. Nothing leaves this
// computer.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type askItem struct {
	ID       string   `json:"id"`
	Root     string   `json:"root"`
	Project  string   `json:"project"`
	Text     string   `json:"text"`
	Created  int64    `json:"created"` // unix ms
	Status   string   `json:"status"`  // open, taken, done, cancelled
	Plan     string   `json:"plan,omitempty"`
	Taken    int64    `json:"taken,omitempty"`
	Versions []string `json:"versions,omitempty"` // lane names built for it
	Picked   string   `json:"picked,omitempty"`
	Run      *askRun  `json:"run,omitempty"` // an agent localplace started for it (askrun.go)
	Updated  int64    `json:"updated"`
}

var askMu sync.Mutex // one writer at a time in this process

func asksDir() string { return filepath.Join(configDir(), "asks") }

func validAskID(id string) bool {
	if len(id) != 12 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func saveAsk(a *askItem) error {
	a.Updated = time.Now().UnixMilli()
	os.MkdirAll(asksDir(), 0o700)
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(asksDir(), a.ID+".json")
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func loadAsk(id string) (*askItem, error) {
	if !validAskID(id) {
		return nil, fmt.Errorf("no ask %q", id)
	}
	b, err := os.ReadFile(filepath.Join(asksDir(), id+".json"))
	if err != nil {
		return nil, fmt.Errorf("no ask %q", id)
	}
	var a askItem
	return &a, json.Unmarshal(b, &a)
}

// allAsks, newest first.
func allAsks() []*askItem {
	files, _ := filepath.Glob(filepath.Join(asksDir(), "*.json"))
	out := []*askItem{}
	for _, f := range files {
		if a, err := loadAsk(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out
}

func newAsk(root, text string) (*askItem, error) {
	text = cleanText(text, 2000)
	if text == "" {
		return nil, errors.New("say what you want first")
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, errors.New("pick a project")
	}
	root = repoRoot(root)
	b := make([]byte, 6)
	rand.Read(b)
	a := &askItem{ID: hex.EncodeToString(b), Root: root, Project: filepath.Base(root), Text: text, Created: time.Now().UnixMilli(), Status: "open"}
	askMu.Lock()
	defer askMu.Unlock()
	return a, saveAsk(a)
}

// updateAsk loads, changes and saves an ask.
func updateAsk(id string, f func(a *askItem) error) (*askItem, error) {
	askMu.Lock()
	defer askMu.Unlock()
	a, err := loadAsk(id)
	if err != nil {
		return nil, err
	}
	if err := f(a); err != nil {
		return nil, err
	}
	return a, saveAsk(a)
}

// askVersionDecided: your call on a version built for an ask. A pick
// finishes the ask; "needs work" leaves it with the agent.
func askVersionDecided(id, version string, picked bool) {
	if id == "" {
		return
	}
	updateAsk(id, func(a *askItem) error {
		if picked {
			a.Status, a.Picked = "done", version
		} else if a.Status == "done" && a.Picked == version {
			a.Status, a.Picked = "taken", ""
		}
		return nil
	})
}

// askNews: asks in these projects this session hasn't heard about yet.
type askWatch struct {
	mu    sync.Mutex
	heard map[string]bool
}

func (w *askWatch) take(roots []string) []string {
	in := map[string]bool{}
	for _, r := range roots {
		if r != "" {
			in[filepath.Clean(r)] = true
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.heard == nil {
		w.heard = map[string]bool{}
	}
	out := []string{}
	for _, a := range allAsks() {
		if a.Status != "open" || !in[filepath.Clean(a.Root)] || w.heard[a.ID] {
			continue
		}
		w.heard[a.ID] = true
		out = append(out, fmt.Sprintf("ask %s (%s): %q", a.ID, a.Project, a.Text))
	}
	return out
}

// roots are the projects this session works in: its folder and its lanes'.
func (s *mcpServer) roots() []string {
	out := []string{}
	if dir, err := os.Getwd(); err == nil {
		out = append(out, repoRoot(dir))
	}
	for _, l := range s.lab.laneList() {
		out = append(out, l.root())
	}
	return out
}

func (s *mcpServer) toolAsks(json.RawMessage) (string, error) {
	in := map[string]bool{}
	for _, r := range s.roots() {
		in[filepath.Clean(r)] = true
	}
	var b strings.Builder
	for _, a := range allAsks() {
		if !in[filepath.Clean(a.Root)] || a.Status == "done" || a.Status == "cancelled" {
			continue
		}
		fmt.Fprintf(&b, "ask %s · %s · %s · asked %s\n  %s\n", a.ID, a.Project, a.Status, time.UnixMilli(a.Created).Format("Jan 2 15:04"), a.Text)
		if a.Plan != "" {
			fmt.Fprintf(&b, "  plan: %s\n", a.Plan)
		}
		if len(a.Versions) > 0 {
			fmt.Fprintf(&b, "  versions: %s\n", strings.Join(a.Versions, ", "))
		}
	}
	if b.Len() == 0 {
		return "No open asks for this project. The user adds them in the localplace app's Inbox.", nil
	}
	return b.String() + "\nTake one with ask_take before you work on it, so the user sees it's yours.", nil
}

func (s *mcpServer) toolAskTake(args json.RawMessage) (string, error) {
	p, err := parse[struct{ ID, Plan string }](args)
	if err != nil {
		return "", err
	}
	plan := cleanText(p.Plan, 600)
	if plan == "" {
		return "", errors.New("plan is required: what you'll try, in a sentence or two (the user reads it)")
	}
	a, err := updateAsk(p.ID, func(a *askItem) error {
		switch a.Status {
		case "done", "cancelled":
			return fmt.Errorf("ask %s is %s", a.ID, a.Status)
		}
		a.Status, a.Plan, a.Taken = "taken", plan, time.Now().UnixMilli()
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Ask %s is yours; the user sees your plan. Build each version in a lane started with branch, then lane_ready with ask: %q to put it in their inbox.", a.ID, a.ID), nil
}

// askProject is a project you can ask about in the app.
type askProject struct {
	Name  string `json:"name"`
	Root  string `json:"root"`
	Agent bool   `json:"agent"` // an agent session is working there now
}

// inboxAsks is the app's Asked list (recent, not cancelled) and the
// projects to ask about: wherever agents work or have worked.
func inboxAsks(live []agentInfo, dirs []string) ([]*askItem, []askProject) {
	agentRoots := map[string]bool{}
	for _, a := range live {
		if a.Dir != "" {
			agentRoots[filepath.Clean(rootOf(a.Dir))] = true
		}
		for _, l := range a.Lanes {
			if l.Root != "" {
				agentRoots[filepath.Clean(l.Root)] = true
			}
		}
	}
	asks := []*askItem{}
	week := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	all := allAsks()
	for _, a := range all {
		if a.Status == "cancelled" || (a.Status == "done" && a.Updated < week) || len(asks) >= 20 {
			continue
		}
		asks = append(asks, a)
	}
	projects := []askProject{}
	seen := map[string]bool{}
	add := func(root string) {
		if root == "" {
			return
		}
		root = filepath.Clean(root)
		if seen[root] {
			return
		}
		if !folderReady(root) {
			return
		}
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			return
		}
		seen[root] = true
		projects = append(projects, askProject{Name: filepath.Base(root), Root: root, Agent: agentRoots[root]})
	}
	for r := range agentRoots {
		add(r)
	}
	for _, d := range dirs {
		add(rootOf(d))
	}
	for _, a := range all {
		add(a.Root)
	}
	sort.SliceStable(projects, func(i, j int) bool {
		if projects[i].Agent != projects[j].Agent {
			return projects[i].Agent
		}
		return projects[i].Name < projects[j].Name
	})
	return asks, projects
}

// rootOf is repoRoot, remembered: the app asks every few seconds.
var rootCache sync.Map

func rootOf(dir string) string {
	if dir == "" {
		return ""
	}
	if r, ok := rootCache.Load(dir); ok {
		return r.(string)
	}
	if !folderReady(dir) {
		return dir
	}
	r := repoRoot(dir)
	rootCache.Store(dir, r)
	return r
}
