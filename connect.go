package main

// localplace connect: give every AI agent on this computer localplace's
// tools, in one go. It finds the agents (Claude Code, Claude Desktop, Codex,
// Cursor, Gemini CLI, VS Code, Windsurf), shows which have localplace
// already, and adds it to the rest: through the agent's own command when it
// has one (claude mcp add), otherwise by adding one entry to its MCP
// settings file. Everything else in those files is left as it was, and a
// copy of each file is kept next to it first (*.localplace-backup).

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

func init() { subcommands["connect"] = cmdConnect }

type agentTarget struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Found     bool   `json:"found"`     // installed here
	Connected bool   `json:"connected"` // has localplace
	Where     string `json:"where"`     // its settings file, or how it's connected
	Note      string `json:"note,omitempty"`
}

// agentKind says how localplace is added to one agent.
type agentKind struct {
	key, name string
	file      func(home string) string // its MCP settings file ("" if it has none here)
	section   string                   // JSON key holding servers: mcpServers or servers
	vscode    bool                     // entries need "type": "stdio"
	toml      bool                     // Codex: TOML
	found     func(home string) bool
	after     string // what to do after connecting
}

func appSupport(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support")
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return d
		}
		return filepath.Join(home, "AppData", "Roaming")
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return d
	}
	return filepath.Join(home, ".config")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

var agentKinds = []agentKind{
	{key: "claude-code", name: "Claude Code",
		file:  func(h string) string { return filepath.Join(h, ".claude.json") },
		found: func(h string) bool { return claudePath() != "" || exists(filepath.Join(h, ".claude.json")) },
		after: "Start a new Claude Code session to use it."},
	{key: "claude-desktop", name: "Claude Desktop", section: "mcpServers",
		file:  func(h string) string { return filepath.Join(appSupport(h), "Claude", "claude_desktop_config.json") },
		found: func(h string) bool { return exists(filepath.Join(appSupport(h), "Claude")) },
		after: "Quit and reopen the Claude app to use it."},
	{key: "codex", name: "Codex", toml: true,
		file: func(h string) string {
			if d := os.Getenv("CODEX_HOME"); d != "" {
				return filepath.Join(d, "config.toml")
			}
			return filepath.Join(h, ".codex", "config.toml")
		},
		found: func(h string) bool {
			_, err := exec.LookPath("codex")
			return err == nil || exists(filepath.Join(h, ".codex"))
		},
		after: "Start a new Codex session to use it."},
	{key: "cursor", name: "Cursor", section: "mcpServers",
		file:  func(h string) string { return filepath.Join(h, ".cursor", "mcp.json") },
		found: func(h string) bool { return exists(filepath.Join(h, ".cursor")) },
		after: "Cursor picks it up in a new chat (Settings → MCP shows it)."},
	{key: "gemini", name: "Gemini CLI", section: "mcpServers",
		file: func(h string) string { return filepath.Join(h, ".gemini", "settings.json") },
		found: func(h string) bool {
			_, err := exec.LookPath("gemini")
			return err == nil || exists(filepath.Join(h, ".gemini"))
		},
		after: "Start a new Gemini CLI session to use it."},
	{key: "vscode", name: "VS Code", section: "servers", vscode: true,
		file:  func(h string) string { return filepath.Join(appSupport(h), "Code", "User", "mcp.json") },
		found: func(h string) bool { return exists(filepath.Join(appSupport(h), "Code", "User")) },
		after: "VS Code's agent mode picks it up (you may be asked to trust it)."},
	{key: "windsurf", name: "Windsurf", section: "mcpServers",
		file:  func(h string) string { return filepath.Join(h, ".codeium", "windsurf", "mcp_config.json") },
		found: func(h string) bool { return exists(filepath.Join(h, ".codeium", "windsurf")) },
		after: "Refresh MCP servers in Windsurf to use it."},
}

// lpCommand is what agents run: this program, by its full path (apps
// started from the Dock have a short PATH).
var lpCommand = func() string {
	if p := os.Getenv("LOCALPLACE_CONNECT_BIN"); p != "" {
		return p
	}
	self, err := os.Executable()
	if err != nil {
		return "localplace"
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return self
}

func agentTargets() []agentTarget {
	home, _ := os.UserHomeDir()
	out := []agentTarget{}
	for _, k := range agentKinds {
		t := agentTarget{Key: k.key, Name: k.name, Found: k.found(home), Where: k.file(home)}
		t.Connected = k.connected(home)
		if t.Connected {
			t.Note = k.after
		}
		out = append(out, t)
	}
	return out
}

func (k agentKind) connected(home string) bool {
	b, err := os.ReadFile(k.file(home))
	if err != nil {
		return false
	}
	if k.toml {
		return strings.Contains(string(b), "[mcp_servers.localplace]")
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	sec := k.section
	if sec == "" {
		sec = "mcpServers"
	}
	servers, _ := m[sec].(map[string]any)
	_, ok := servers["localplace"]
	return ok
}

func findKind(key string) (agentKind, bool) {
	for _, k := range agentKinds {
		if k.key == key {
			return k, true
		}
	}
	return agentKind{}, false
}

// connectAgent adds (or, with remove, takes out) localplace for one agent.
func connectAgent(key string, remove bool) (string, error) {
	k, ok := findKind(key)
	if !ok {
		return "", fmt.Errorf("unknown agent %q", key)
	}
	home, _ := os.UserHomeDir()
	cmd := lpCommand()
	switch {
	case k.key == "claude-code":
		claude := claudePath()
		if claude == "" {
			return "", errors.New("Claude Code's claude command isn't installed here")
		}
		exec.Command(claude, "mcp", "remove", "--scope", "user", "localplace").Run() // so a moved localplace is updated
		if remove {
			return "Removed localplace from Claude Code.", nil
		}
		if out, err := exec.Command(claude, "mcp", "add", "--scope", "user", "localplace", "--", cmd, "mcp").CombinedOutput(); err != nil {
			return "", fmt.Errorf("claude mcp add: %v: %s", err, strings.TrimSpace(string(out)))
		}
	case k.toml:
		if err := editTOML(k.file(home), cmd, remove); err != nil {
			return "", err
		}
	default:
		if err := editJSON(k.file(home), k.section, k.vscode, cmd, remove); err != nil {
			return "", err
		}
	}
	if remove {
		return "Removed localplace from " + k.name + ".", nil
	}
	return "Connected " + k.name + ". " + k.after, nil
}

func backup(path string) {
	if b, err := os.ReadFile(path); err == nil {
		os.WriteFile(path+".localplace-backup", b, 0o600)
	}
}

func writeKeepMode(path string, b []byte) error {
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".localplace-tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// editJSON sets (or removes) section.localplace, keeping everything else.
func editJSON(path, section string, vscode bool, cmd string, remove bool) error {
	m := map[string]any{}
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			// Comments or trailing commas (JSONC): don't risk rewriting it.
			return fmt.Errorf("%s has comments or isn't plain JSON, so localplace won't rewrite it. Add this under %q yourself: %s", path, section, jsonEntry(vscode, cmd))
		}
	}
	servers, _ := m[section].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if remove {
		if _, ok := servers["localplace"]; !ok {
			return nil
		}
		delete(servers, "localplace")
	} else {
		servers["localplace"] = entryMap(vscode, cmd)
	}
	m[section] = servers
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	backup(path)
	return writeKeepMode(path, append(b, '\n'))
}

func entryMap(vscode bool, cmd string) map[string]any {
	e := map[string]any{"command": cmd, "args": []string{"mcp"}}
	if vscode {
		e["type"] = "stdio"
	}
	return e
}

func jsonEntry(vscode bool, cmd string) string {
	b, _ := json.Marshal(entryMap(vscode, cmd))
	return `"localplace": ` + string(b)
}

// editTOML adds (or removes) Codex's [mcp_servers.localplace] block.
func editTOML(path, cmd string, remove bool) error {
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = nil
	}
	var kept []string
	skip := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") {
			skip = t == "[mcp_servers.localplace]" || strings.HasPrefix(t, "[mcp_servers.localplace.")
		}
		if !skip {
			kept = append(kept, ln)
		}
	}
	if !remove {
		q, _ := json.Marshal(cmd) // a JSON string is a valid TOML basic string
		if len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) != "" {
			kept = append(kept, "")
		}
		kept = append(kept, "[mcp_servers.localplace]", "command = "+string(q), `args = ["mcp"]`)
	}
	backup(path)
	return writeKeepMode(path, []byte(strings.Join(kept, "\n")+"\n"))
}

func cmdConnect(args []string) {
	remove, yes, list := false, false, false
	var only []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--remove" || a == "remove":
			remove = true
		case a == "--yes" || a == "-y":
			yes = true
		case a == "--list" || a == "list":
			list = true
		case a == "--only" && i+1 < len(args):
			i++
			only = strings.Split(args[i], ",")
		case a == "-h" || a == "--help" || a == "help":
			fmt.Println("localplace connect: give your AI agents localplace's tools.\n\n  localplace connect              add localplace to every agent found (asks first)\n  localplace connect --list       show agents and whether they have it\n  localplace connect --only cursor,codex\n  localplace connect --remove     take it out again\n  -y, --yes                       don't ask\n\nAgents: claude-code, claude-desktop, codex, cursor, gemini, vscode, windsurf.\nA copy of each settings file is kept next to it (*.localplace-backup).")
			return
		default:
			fmt.Fprintf(os.Stderr, "localplace connect: unknown option %q (try --help)\n", a)
			os.Exit(2)
		}
	}
	ts := agentTargets()
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].Found && !ts[j].Found })
	var todo []agentTarget
	fmt.Println("AI agents on this computer:")
	for _, t := range ts {
		state := "not installed"
		switch {
		case t.Connected:
			state = "has localplace"
		case t.Found:
			state = "found"
		}
		fmt.Printf("  %-15s %s\n", t.Name, state)
		want := len(only) == 0 || contains(only, t.Key)
		if !want || !t.Found {
			continue
		}
		switch {
		case remove && t.Connected, !remove && (!t.Connected || len(only) > 0): // --only re-connects (e.g. after localplace moved)
			todo = append(todo, t)
		}
	}
	if list {
		return
	}
	if len(todo) == 0 {
		if remove {
			fmt.Println("\nNo agent has localplace to remove.")
		} else {
			fmt.Println("\nEvery agent found already has localplace.")
		}
		return
	}
	names := []string{}
	for _, t := range todo {
		names = append(names, t.Name)
	}
	verb := "Connect localplace to"
	if remove {
		verb = "Remove localplace from"
	}
	if !yes {
		fmt.Printf("\n%s %s? [Y/n] ", verb, strings.Join(names, ", "))
		ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(ans)); a != "" && a != "y" && a != "yes" {
			fmt.Println("Nothing changed.")
			return
		}
	}
	fmt.Println()
	failed := false
	for _, t := range todo {
		msg, err := connectAgent(t.Key, remove)
		if err != nil {
			failed = true
			fmt.Printf("  %s: %v\n", t.Name, err)
			continue
		}
		fmt.Println("  " + msg)
	}
	if failed {
		os.Exit(1)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if strings.TrimSpace(x) == s {
			return true
		}
	}
	return false
}
