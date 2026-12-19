package main

// Saved versions: what keeps the inbox there after the agent's session ends.
// When an agent marks a lane ready (lane_ready), a short summary of it is
// saved on this computer: its branch, how to start it, what it changes,
// what to try and its test counts. Only committed work survives, because
// the lane's checkout goes with the session; the branch stays.
//
// The localplace app lists saved versions in the inbox, can start one in
// its own lane to try (in privvy or on the phone), and takes your pick or
// "needs work". Your call goes into the project's decisions file at once,
// and the next agent session in that project hears it in its first reply.
//
// Saved in configDir()/versions, one small JSON file per version. Nothing
// leaves this computer.

import (
	"crypto/sha256"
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

type savedVersion struct {
	ID      string     `json:"id"`
	Root    string     `json:"root"`    // the project (repo) folder
	Project string     `json:"project"` // its name
	Name    string     `json:"name"`
	Branch  string     `json:"branch"`
	Dir     string     `json:"dir"` // the folder the agent started the lane in (a subfolder of root, maybe)
	Command string     `json:"command"`
	Setup   string     `json:"setup,omitempty"`
	EnvFile string     `json:"envFile,omitempty"`
	Copy    []string   `json:"copy,omitempty"`
	Ready   readyInfo  `json:"ready"`
	Ask     string     `json:"ask,omitempty"` // the ask it answers
	Commit  string     `json:"commit"`        // the branch's commit when it was saved
	Dirty   bool       `json:"dirty"`         // had uncommitted changes then: those aren't kept
	Pass    int        `json:"pass"`
	Fail    int        `json:"fail"`
	Change  string     `json:"change"`
	Notes   []string   `json:"notes,omitempty"` // the newest notes from the agent and you
	Saved   int64      `json:"saved"`           // unix ms
	Verdict string     `json:"verdict,omitempty"`
	Why     string     `json:"why,omitempty"`
	Decided int64      `json:"decided,omitempty"`
	Running *runningAt `json:"running,omitempty"` // filled in by the app while it runs this version
	Proof   *proof     `json:"proof,omitempty"`
	HasShot bool       `json:"hasShot,omitempty"` // <id>.png beside it
	Reviews []review   `json:"reviews,omitempty"` // filled in for the app
}

type runningAt struct {
	Port  int    `json:"port"`
	Phone string `json:"phone"` // QR (SVG) that pairs a phone with it
}

func versionsDir() string { return filepath.Join(configDir(), "versions") }

func versionID(root, name string) string {
	h := sha256.Sum256([]byte(filepath.Clean(root)))
	return hex.EncodeToString(h[:4]) + "-" + name
}

func versionPath(id string) string { return filepath.Join(versionsDir(), id+".json") }

func saveVersion(v *savedVersion) error {
	os.MkdirAll(versionsDir(), 0o700)
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := versionPath(v.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, versionPath(v.ID))
}

func loadVersion(id string) (*savedVersion, error) {
	if !validVersionID(id) {
		return nil, errors.New("no such version")
	}
	b, err := os.ReadFile(versionPath(id))
	if err != nil {
		return nil, errors.New("that version isn't saved anymore")
	}
	var v savedVersion
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func validVersionID(id string) bool {
	h, name, ok := strings.Cut(id, "-")
	if !ok || len(h) != 8 || !laneName.MatchString(name) {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil
}

func savedVersions() []*savedVersion {
	files, _ := filepath.Glob(filepath.Join(versionsDir(), "*.json"))
	out := []*savedVersion{}
	for _, f := range files {
		if v, err := loadVersion(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ready.When > out[j].Ready.When })
	return out
}

// save writes the lane as a saved version (it must have a branch).
func (l *lane) save() (*savedVersion, error) {
	r := l.readyNow()
	if r == nil {
		return nil, errors.New("not ready")
	}
	if l.Branch == "" || l.repo == "" {
		return nil, errors.New("only lanes started with branch can be kept after the session")
	}
	commit, _ := git(l.repo, "rev-parse", "--short", "refs/heads/"+l.Branch)
	l.mu.Lock()
	askID := l.ask
	l.mu.Unlock()
	v := &savedVersion{Ask: askID, ID: versionID(l.root(), l.Name), Root: l.root(), Project: filepath.Base(l.root()), Name: l.Name, Branch: l.Branch,
		Dir: l.Dir, Command: l.Command, Setup: l.Setup, EnvFile: l.EnvFile, Copy: l.Copy, Ready: *r, Commit: commit,
		Dirty: l.dirty(), Change: l.diffSize(), Saved: time.Now().UnixMilli()}
	if v.Dir == "" {
		v.Dir = l.root()
	}
	rec := l.record()
	for _, it := range latest(rec) {
		if it.OK {
			v.Pass++
		} else {
			v.Fail++
		}
	}
	v.Proof = l.proofNow()
	if v.Proof.Shot > 0 {
		if png := l.shot(v.Proof.Shot); len(png) > 0 {
			os.MkdirAll(versionsDir(), 0o700)
			if os.WriteFile(versionPath(v.ID)+".png", png, 0o600) == nil {
				v.HasShot = true
			}
		}
		v.Proof.Shot = 0
	}
	for i := len(rec) - 1; i >= 0 && len(v.Notes) < 6; i-- {
		if rec[i].Kind == "note" {
			v.Notes = append(v.Notes, rec[i].By+": "+cleanText(rec[i].What, 300))
		}
	}
	return v, saveVersion(v)
}

// saveReady keeps every ready, undecided lane when the session ends.
func (b *lab) saveReady() {
	for _, l := range b.laneList() {
		if l.readyNow() != nil {
			l.save()
		}
	}
}

// takeOver: a new lane with a saved version's name and branch continues it.
// If the branch hasn't moved, it's still ready to try; the saved copy goes,
// since the live lane now speaks for it (and is saved again when it ends).
func (l *lane) takeOver() {
	if l.Branch == "" || l.repo == "" {
		return
	}
	v, err := loadVersion(versionID(l.root(), l.Name))
	if err != nil || v.Branch != l.Branch || v.Verdict != "" {
		return
	}
	if head, _ := git(l.repo, "rev-parse", "--short", "refs/heads/"+l.Branch); head == v.Commit {
		l.add(iteration{Kind: "ready", What: v.Ready.Summary, Detail: v.Ready.Try, OK: true, By: "agent"})
	}
	l.mu.Lock()
	l.ask = v.Ask
	l.mu.Unlock()
	os.Remove(versionPath(v.ID))
}

// awayNews is what the person decided about saved versions of this project
// while no agent was running there. Each is told once.
func awayNews(root string) []string {
	out := []string{}
	if root == "" {
		return out
	}
	root = filepath.Clean(root)
	for _, v := range savedVersions() {
		if v.Verdict == "" || filepath.Clean(v.Root) != root {
			continue
		}
		msg := fmt.Sprintf("while you were away, the user picked version %s (branch %s) as the one to keep", v.Name, v.Branch)
		if v.Verdict != "picked" {
			msg = fmt.Sprintf("while you were away, the user sent version %s (branch %s) back: needs work", v.Name, v.Branch)
		}
		if v.Why != "" {
			msg += fmt.Sprintf(": %q", v.Why)
		}
		out = append(out, msg)
		os.Remove(versionPath(v.ID))
	}
	return out
}

// The app's own lanes: saved versions started from the inbox to try.
type versionRunner struct {
	mu  sync.Mutex
	lab *lab
	ids map[string]string // version id -> lane name in lab
}

var appVersions = &versionRunner{lab: newLab(), ids: map[string]string{}}

func (vr *versionRunner) lane(id string) *lane {
	vr.mu.Lock()
	name := vr.ids[id]
	vr.mu.Unlock()
	if name == "" {
		return nil
	}
	return vr.lab.lane(name)
}

func (vr *versionRunner) start(id string) (*lane, error) {
	if l := vr.lane(id); l != nil && l.running() {
		return l, nil
	}
	vr.stop(id)
	v, err := loadVersion(id)
	if err != nil {
		return nil, err
	}
	if _, err := git(v.Root, "rev-parse", "--verify", "refs/heads/"+v.Branch); err != nil {
		return nil, fmt.Errorf("branch %s isn't in %s anymore", v.Branch, v.Root)
	}
	dir := v.Dir
	if _, err := os.Stat(dir); err != nil {
		dir = v.Root
	}
	l, err := vr.lab.startLane(laneOptions{Name: v.Name, Command: v.Command, Ref: v.Branch, Branch: v.Branch, Dir: dir, Setup: v.Setup, EnvFile: v.EnvFile, Copy: v.Copy})
	if err != nil {
		if strings.Contains(err.Error(), "already") {
			return nil, fmt.Errorf("branch %s is checked out somewhere else (an agent may still have it open). Close that first", v.Branch)
		}
		return nil, err
	}
	vr.mu.Lock()
	vr.ids[id] = l.Name
	vr.mu.Unlock()
	return l, nil
}

func (vr *versionRunner) stop(id string) {
	vr.mu.Lock()
	name := vr.ids[id]
	delete(vr.ids, id)
	vr.mu.Unlock()
	if name != "" {
		vr.lab.stopLane(name, false) // refuses (keeps it running) if someone edited its checkout
	}
}

func (vr *versionRunner) stopAll() { vr.lab.stopAll() }

// inboxSaved is the saved versions for the app: those no live lane speaks
// for, each with where the app runs it, if it does.
func inboxSaved(live []agentInfo) []*savedVersion {
	liveIDs := map[string]bool{}
	for _, a := range live {
		for _, l := range a.Lanes {
			if l.Root != "" {
				liveIDs[versionID(l.Root, l.Name)] = true
			}
		}
	}
	out := []*savedVersion{}
	for _, v := range savedVersions() {
		if liveIDs[v.ID] || v.Verdict != "" {
			continue
		}
		v.Reviews = loadReviews(v.ID)
		if l := appVersions.lane(v.ID); l != nil && l.running() {
			v.Running = &runningAt{Port: l.Port}
			if link := l.inviteLink(); link != "" {
				v.Running.Phone = qrSVG(link)
			}
		}
		out = append(out, v)
	}
	return out
}

// decideSaved records your call on a saved version: the decisions file now,
// the agent at its next session in the project.
func decideSaved(id string, picked bool, why string) error {
	v, err := loadVersion(id)
	if err != nil {
		return err
	}
	why = cleanText(why, 500)
	v.Verdict, v.Why, v.Decided = "picked", why, time.Now().UnixMilli()
	kind := "Picked"
	if !picked {
		v.Verdict, kind = "needs work", "Needs work"
	}
	line := fmt.Sprintf("%s: version %s (%s), %s", kind, v.Name, v.Branch, strings.TrimSuffix(v.Ready.Summary, "."))
	if why != "" {
		line += ". Why: " + why
	}
	if _, err := appendDecision(v.Root, line); err != nil {
		return err
	}
	appVersions.stop(id)
	dropReviews(id)
	askVersionDecided(v.Ask, v.Name, picked)
	return saveVersion(v)
}
