package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAskRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	a, err := newAsk(repo, "Make it faster")
	if err != nil {
		t.Fatal(err)
	}

	// Off by default: nothing starts.
	asker.tick()
	if got, _ := loadAsk(a.ID); got.Run != nil {
		t.Fatal("started while off")
	}

	// On, with a stand-in agent: it starts once, in the project, with the ask.
	saveRunner(runnerConfig{On: true, Command: `echo "ask=$LOCALPLACE_ASK"; pwd; echo "$LOCALPLACE_PROMPT" | head -1; sleep 0.3`})
	asker.tick()
	if !asker.running(a.ID) {
		t.Fatal("should have started")
	}
	asker.tick() // never twice
	deadline := time.Now().Add(10 * time.Second)
	for asker.running(a.ID) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	got, _ := loadAsk(a.ID)
	if got.Run == nil || got.Run.Ended == 0 || got.Run.Exit != "finished" || got.Run.By != "your command" {
		t.Fatalf("run: %+v", got.Run)
	}
	log, err := askLog(a.ID)
	if err != nil || !strings.Contains(log, "ask="+a.ID) || !strings.Contains(log, filepath.Base(repo)) || !strings.Contains(log, "localplace app started you") {
		t.Fatalf("log: %v\n%s", err, log)
	}
	asker.tick()
	if asker.running(a.ID) {
		t.Fatal("an ask gets one run on its own; you can start another")
	}

	// Stop ends a run.
	b, _ := newAsk(repo, "Another")
	saveRunner(runnerConfig{On: true, Command: "sleep 30"})
	if err := asker.start(b.ID); err != nil {
		t.Fatal(err)
	}
	asker.stop(b.ID)
	for i := 0; i < 100; i++ {
		if g, _ := loadAsk(b.ID); g.Run != nil && g.Run.Ended != 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if g, _ := loadAsk(b.ID); g.Run == nil || g.Run.Exit != "stopped" {
		t.Fatalf("stopped run: %+v", g.Run)
	}
	if _, err := askLog("../x"); err == nil {
		t.Fatal("log ids are checked")
	}
}

// The default agent: Claude Code, restricted, with only localplace's tools.
func TestAskCommandClaude(t *testing.T) {
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	old := claudePath
	defer func() { claudePath = old }()
	claudePath = func() string { return "" }
	a := &askItem{ID: "aabbccddeeff", Root: t.TempDir(), Project: "shop", Text: "Faster checkout"}
	if _, _, err := askCommand(a, runnerConfig{}); err == nil || !strings.Contains(err.Error(), "isn't installed") {
		t.Fatalf("no claude: %v", err)
	}
	claudePath = func() string { return "/bin/claude" }
	c, by, err := askCommand(a, runnerConfig{})
	if err != nil {
		t.Fatal(err)
	}
	args := c.Args[1:]
	if by != "Claude Code" || args[0] != "-p" || !strings.Contains(args[1], `"Faster checkout"`) || c.Dir != a.Root {
		t.Fatalf("command: %q in %s", args, c.Dir)
	}
	for _, want := range []string{"--restricted", "--strict-mcp-config", "--mcp-config", "--allowedTools", "mcp__localplace", "--add-dir"} {
		if !slices.Contains(args, want) {
			t.Fatalf("missing %s: %q", want, args)
		}
	}
	for _, bad := range []string{"bypassPermissions", "--dangerously-skip-permissions"} {
		if slices.Contains(args, bad) {
			t.Fatalf("must not use %s", bad)
		}
	}
	cfg, _ := os.ReadFile(filepath.Join(configDir(), "ask-agent-mcp.json"))
	if !strings.Contains(string(cfg), `"localplace"`) || !strings.Contains(string(cfg), `"mcp"`) || strings.Contains(string(cfg), "LOCALPLACE_ROLE") {
		t.Fatalf("mcp config: %s", cfg)
	}
	// A reviewer's localplace server knows it's a reviewer.
	c, _, err = agentCommand("review it", a.Root, runnerConfig{}, "LOCALPLACE_ROLE=reviewer")
	if err != nil {
		t.Fatal(err)
	}
	rcfg, _ := os.ReadFile(filepath.Join(configDir(), "ask-agent-mcp-reviewer.json"))
	if !strings.Contains(string(rcfg), `"LOCALPLACE_ROLE":"reviewer"`) || !slices.Contains(c.Args, filepath.Join(configDir(), "ask-agent-mcp-reviewer.json")) {
		t.Fatalf("reviewer mcp config: %s %q", rcfg, c.Args)
	}
}

func TestAskCommandCodex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME layout")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	a := &askItem{ID: "aabbccddeeff", Root: t.TempDir(), Project: "shop", Text: "x"}
	if _, _, err := askCommand(a, runnerConfig{Agent: "codex"}); err == nil || !strings.Contains(err.Error(), "connect Codex") {
		t.Fatalf("not connected: %v", err)
	}
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	connectAgent("codex", false)
	c, by, err := askCommand(a, runnerConfig{Agent: "codex"})
	if err != nil || by != "Codex" || !strings.Contains(strings.Join(c.Args, " "), "codex exec --sandbox workspace-write") {
		t.Fatalf("codex: %v %q", err, c.Args)
	}
	if _, _, err := askCommand(a, runnerConfig{Agent: "custom"}); err == nil {
		t.Fatal("custom needs a command")
	}
}
