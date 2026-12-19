package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConnectAgents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME layout")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("LOCALPLACE_CONNECT_BIN", "/opt/lp/localplace")
	old := claudePath
	defer func() { claudePath = old }()
	claudePath = func() string { return "" }

	// Cursor with another server already; Codex with other settings; Gemini with JSONC.
	os.MkdirAll(filepath.Join(home, ".cursor"), 0o755)
	os.WriteFile(filepath.Join(home, ".cursor", "mcp.json"), []byte(`{"mcpServers":{"other":{"command":"x"}},"keep":1}`), 0o644)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"o\"\n\n[desktop]\nx = 1\n"), 0o600)
	os.MkdirAll(filepath.Join(home, ".gemini"), 0o755)
	os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), []byte("{\n // mine\n \"theme\": \"x\"\n}"), 0o644)

	by := map[string]agentTarget{}
	for _, a := range agentTargets() {
		by[a.Key] = a
	}
	if !by["cursor"].Found || by["cursor"].Connected || !by["codex"].Found || by["windsurf"].Found {
		t.Fatalf("detect: %+v", by)
	}

	if _, err := connectAgent("cursor", false); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	b, _ := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	json.Unmarshal(b, &m)
	srv := m["mcpServers"].(map[string]any)
	lp := srv["localplace"].(map[string]any)
	if srv["other"] == nil || m["keep"] == nil || lp["command"] != "/opt/lp/localplace" || lp["args"].([]any)[0] != "mcp" {
		t.Fatalf("cursor: %s", b)
	}
	if !exists(filepath.Join(home, ".cursor", "mcp.json.localplace-backup")) {
		t.Fatal("backup kept")
	}

	for i := 0; i < 2; i++ { // twice: no duplicate block
		if _, err := connectAgent("codex", false); err != nil {
			t.Fatal(err)
		}
	}
	tb, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if strings.Count(string(tb), "[mcp_servers.localplace]") != 1 || !strings.Contains(string(tb), `command = "/opt/lp/localplace"`) || !strings.Contains(string(tb), "[desktop]\nx = 1") {
		t.Fatalf("codex:\n%s", tb)
	}

	if _, err := connectAgent("gemini", false); err == nil || !strings.Contains(err.Error(), "won't rewrite") {
		t.Fatalf("JSONC must be left alone: %v", err)
	}
	if gb, _ := os.ReadFile(filepath.Join(home, ".gemini", "settings.json")); !strings.Contains(string(gb), "// mine") {
		t.Fatal("gemini file changed")
	}

	// VS Code entries carry type stdio; a new file is created.
	if _, err := connectAgent("vscode", false); err != nil {
		t.Fatal(err)
	}
	vb, _ := os.ReadFile(filepath.Join(appSupport(home), "Code", "User", "mcp.json"))
	if !strings.Contains(string(vb), `"servers"`) || !strings.Contains(string(vb), `"stdio"`) {
		t.Fatalf("vscode: %s", vb)
	}

	for _, a := range agentTargets() {
		if (a.Key == "cursor" || a.Key == "codex" || a.Key == "vscode") && !a.Connected {
			t.Fatalf("%s should show connected", a.Key)
		}
	}

	// Remove takes out only ours.
	connectAgent("cursor", true)
	connectAgent("codex", true)
	b, _ = os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	tb, _ = os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if strings.Contains(string(b), "localplace") || !strings.Contains(string(b), "other") || strings.Contains(string(tb), "localplace") || !strings.Contains(string(tb), "[desktop]") {
		t.Fatalf("remove:\n%s\n%s", b, tb)
	}
	if _, err := connectAgent("claude-code", false); err == nil {
		t.Fatal("no claude command: error")
	}
}
