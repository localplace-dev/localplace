package main

// Starting an agent for an ask. Off until you turn it on in the app. When
// it's on and you ask for something in a project where no agent is working,
// the localplace app starts one there, without you watching, to build
// versions for it; they land in your inbox like any others.
//
// The default is Claude Code in restricted mode (claude --restricted -p):
// no shell tool, file edits only inside the project and the version
// checkouts, and localplace as its only MCP server, so every command it runs
// goes through a lane (lane_run), where localplace records it and hides
// secrets. Its output is kept in a log you can read in the app. A run stops
// after two hours, or when you press Stop.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type askRun struct {
	Started int64  `json:"started"`
	Ended   int64  `json:"ended,omitempty"`
	Exit    string `json:"exit,omitempty"` // how it ended, in words
	By      string `json:"by"`             // what ran: "Claude Code" or "your command"
}

type runnerConfig struct {
	On      bool   `json:"on"`
	Agent   string `json:"agent,omitempty"`   // claude (default), codex or custom
	Command string `json:"command,omitempty"` // your own command instead of Claude Code; the prompt is in $LOCALPLACE_PROMPT
	Review  bool   `json:"review,omitempty"`  // start an agent to review each version that lands in the inbox
}

var runnerEvery = 10 * time.Second // how often the app looks for asks and versions to start agents for

const (
	maxAskRuns = 2             // at once
	askRunMax  = 2 * time.Hour // then it's stopped
)

func runnerPath() string { return filepath.Join(configDir(), "ask-agent.json") }

func loadRunner() runnerConfig {
	var c runnerConfig
	b, _ := os.ReadFile(runnerPath())
	json.Unmarshal(b, &c)
	return c
}

func saveRunner(c runnerConfig) error {
	c.Command = strings.TrimSpace(c.Command)
	os.MkdirAll(configDir(), 0o700)
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(runnerPath(), b, 0o600)
}

// claudePath finds the Claude Code command line. Apps opened from the Dock
// get a short PATH, so the usual install places are looked at too.
var claudePath = func() string {
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, ".claude", "local", "claude"),
		"/opt/homebrew/bin/claude", "/usr/local/bin/claude",
		filepath.Join(home, "AppData", "Roaming", "npm", "claude.cmd"),
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// loginPATH is the PATH your terminal has (dev servers need node, npm…).
var loginPATH = sync.OnceValue(func() string {
	if runtime.GOOS == "windows" {
		return os.Getenv("PATH")
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
	}
	out, err := exec.Command(sh, "-l", "-c", `printf %s "$PATH"`).Output()
	if err != nil || len(out) == 0 {
		return os.Getenv("PATH")
	}
	return string(out)
})

// selfPath is this program, run as the agent's localplace MCP server.
var selfPath = os.Executable

func askPrompt(a *askItem) string {
	return fmt.Sprintf(`The localplace app started you: the user asked for something in project %s and no agent was working there. They aren't watching; they'll try what you build later.

Ask %s: %q

Use the localplace tools. Call brief first (it has the project's decisions: don't repeat a rejected approach), then ask_take with id %q and your plan in a sentence. Build one to three versions, each with lane_start and a branch (lane/short-name). Edit files at the lane's path, run commands with lane_run (you have no shell of your own), check pages with look or act, run lane_checks, and commit with lane_commit. Then call lane_ready with ask %q, a one-sentence summary and what to try. Stop when the versions are in the user's inbox.

Don't merge, push, publish, or change files outside the lanes. Don't sign in to anything or use the user's accounts. If the ask can't be done, say why in ask_take's plan and stop.`, a.Project, a.ID, a.Text, a.ID, a.ID)
}

// askCommand builds the command for a run.
func askCommand(a *askItem, cfg runnerConfig) (*exec.Cmd, string, error) {
	return agentCommand(askPrompt(a), a.Root, cfg, "LOCALPLACE_ASK="+a.ID)
}

// agentCommand starts the chosen agent in root with prompt.
func agentCommand(prompt, root string, cfg runnerConfig, extra ...string) (*exec.Cmd, string, error) {
	env := append(os.Environ(), "PATH="+loginPATH(), "LOCALPLACE_PROMPT="+prompt)
	env = append(env, extra...)
	if cfg.Agent == "custom" || (cfg.Agent == "" && cfg.Command != "") {
		if cfg.Command == "" {
			return nil, "", errors.New("set your agent command first")
		}
		c := shellCommand(context.Background(), cfg.Command)
		c.Dir, c.Env = root, env
		return c, "your command", nil
	}
	if cfg.Agent == "codex" {
		// Codex in its workspace-write sandbox, with localplace from its own
		// settings (localplace connect adds it there). Not tested here yet.
		home, _ := os.UserHomeDir()
		if k, _ := findKind("codex"); !k.connected(home) {
			return nil, "", errors.New("connect Codex to localplace first (Settings, Your AI agents)")
		}
		c := shellCommand(context.Background(), `codex exec --sandbox workspace-write "$LOCALPLACE_PROMPT"`)
		c.Dir, c.Env = root, env
		return c, "Codex", nil
	}
	claude := claudePath()
	if claude == "" {
		return nil, "", errors.New("Claude Code isn't installed here (no claude command). Install it, or set your own agent command")
	}
	self, err := selfPath()
	if err != nil {
		return nil, "", err
	}
	server := map[string]any{"command": self, "args": []string{"mcp"}}
	cfgFile := filepath.Join(configDir(), "ask-agent-mcp.json")
	for _, e := range extra {
		if role, ok := strings.CutPrefix(e, "LOCALPLACE_ROLE="); ok {
			server["env"] = map[string]string{"LOCALPLACE_ROLE": role}
			cfgFile = filepath.Join(configDir(), "ask-agent-mcp-"+role+".json")
		}
	}
	mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"localplace": server}})
	if err := os.WriteFile(cfgFile, mcp, 0o600); err != nil {
		return nil, "", err
	}
	lanes := filepath.Join(os.TempDir(), "localplace-lanes")
	os.MkdirAll(lanes, 0o700)
	// The prompt goes first: the list flags after it take every word that follows.
	c := exec.Command(claude, "-p", prompt,
		"--restricted", "--permission-mode", "acceptEdits",
		"--strict-mcp-config", "--mcp-config", cfgFile,
		"--allowedTools", "mcp__localplace",
		"--add-dir", lanes)
	c.Dir, c.Env = root, env
	return c, "Claude Code", nil
}

type askRunner struct {
	mu   sync.Mutex
	runs map[string]*exec.Cmd // ask id -> running command
	quit chan struct{}
}

var asker = &askRunner{runs: map[string]*exec.Cmd{}}

func askLogPath(id string) string { return filepath.Join(configDir(), "ask-logs", id+".log") }

// start runs an agent for the ask now.
func (r *askRunner) start(id string) error {
	a, err := loadAsk(id)
	if err != nil {
		return err
	}
	if a.Status == "done" || a.Status == "cancelled" {
		return fmt.Errorf("that ask is %s", a.Status)
	}
	return r.launch(id, askLogPath(id), a.Root, func() (*exec.Cmd, string, error) { return askCommand(a, loadRunner()) },
		func(run *askRun) { updateAsk(id, func(k *askItem) error { k.Run = run; return nil }) },
		func(how string) {
			updateAsk(id, func(k *askItem) error {
				if k.Run != nil {
					k.Run.Ended, k.Run.Exit = time.Now().UnixMilli(), how
				}
				return nil
			})
		})
}

// launch runs one agent under key (an ask id, or review: and a version
// id), logging to logPath, within the limits shared by asks and reviews.
func (r *askRunner) launch(key, logPath, dir string, build func() (*exec.Cmd, string, error), started func(*askRun), ended func(how string)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runs[key] != nil {
		return nil
	}
	if len(r.runs) >= maxAskRuns {
		return fmt.Errorf("%d agents localplace started are already running; wait for one to finish", maxAskRuns)
	}
	c, by, err := build()
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(logPath), 0o700)
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fmt.Fprintf(logf, "localplace started %s (%s) at %s, in %s\n\n", by, key, time.Now().Format("Jan 2 15:04"), dir)
	c.Stdout, c.Stderr = logf, logf
	setProcessGroup(c)
	if err := c.Start(); err != nil {
		logf.Close()
		return fmt.Errorf("couldn't start the agent: %v", err)
	}
	r.runs[key] = c
	started(&askRun{Started: time.Now().UnixMilli(), By: by})
	go func() {
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		var werr error
		how := "finished"
		select {
		case werr = <-done:
		case <-time.After(askRunMax):
			killTree(c)
			werr = <-done
			how = "stopped after 2 hours"
		}
		if werr != nil && how == "finished" {
			how = "ended: " + werr.Error()
		}
		logf.Close()
		r.mu.Lock()
		if r.runs[key] == c {
			delete(r.runs, key)
		} else {
			how = "stopped"
		}
		r.mu.Unlock()
		ended(how)
	}()
	return nil
}

func (r *askRunner) stop(id string) {
	r.mu.Lock()
	c := r.runs[id]
	delete(r.runs, id)
	r.mu.Unlock()
	if c != nil && c.Process != nil {
		killTree(c)
	}
}

func (r *askRunner) running(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runs[id] != nil
}

func (r *askRunner) stopAll() {
	r.mu.Lock()
	ids := make([]string, 0, len(r.runs))
	for id := range r.runs {
		ids = append(ids, id)
	}
	r.mu.Unlock()
	for _, id := range ids {
		r.stop(id)
	}
}

// tick starts agents for open asks nobody has picked up, while it's on:
// one per project, only where no agent session is working, never twice
// for the same ask on its own.
func (r *askRunner) tick() {
	if !loadRunner().On {
		return
	}
	busy := map[string]bool{}
	for _, a := range agents() {
		if a.Dir != "" {
			busy[filepath.Clean(rootOf(a.Dir))] = true
		}
		for _, l := range a.Lanes {
			if l.Root != "" {
				busy[filepath.Clean(l.Root)] = true
			}
		}
	}
	all := allAsks()
	for _, a := range all {
		if r.running(a.ID) {
			busy[filepath.Clean(a.Root)] = true
		}
	}
	for i := len(all) - 1; i >= 0; i-- { // oldest first
		a := all[i]
		if a.Status != "open" || a.Run != nil || busy[filepath.Clean(a.Root)] {
			continue
		}
		if err := r.start(a.ID); err != nil {
			updateAsk(a.ID, func(k *askItem) error {
				k.Run = &askRun{Started: time.Now().UnixMilli(), Ended: time.Now().UnixMilli(), Exit: "couldn't start: " + err.Error()}
				return nil
			})
			continue
		}
		busy[filepath.Clean(a.Root)] = true
	}
}

func (r *askRunner) loop(quit <-chan struct{}) {
	// Runs from before localplace last quit are over.
	for _, a := range allAsks() {
		if a.Run != nil && a.Run.Ended == 0 {
			updateAsk(a.ID, func(k *askItem) error {
				k.Run.Ended, k.Run.Exit = time.Now().UnixMilli(), "stopped when localplace quit"
				return nil
			})
		}
	}
	endStaleReviewRuns()
	reapLanes() // lanes left by sessions that ended while localplace was closed
	t := time.NewTicker(runnerEvery)
	defer t.Stop()
	for {
		select {
		case <-quit:
			return
		case <-t.C:
			reapLanes()
			r.tick()
			r.reviewTick()
		}
	}
}

// askLog is the end of a run's log, for the app.
func askLog(id string) (string, error) {
	if !validAskID(id) {
		return "", errors.New("no such ask")
	}
	b, err := os.ReadFile(askLogPath(id))
	if err != nil {
		return "", errors.New("no log for that ask")
	}
	if len(b) > 64<<10 {
		b = b[len(b)-64<<10:]
	}
	return string(b), nil
}
