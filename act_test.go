package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Runs only where privvy 0.1.7+ is installed (LOCALPLACE_PRIVVY or the usual places).
func TestAct(t *testing.T) {
	pv := privvyPath()
	if pv == "" || !privvyAtLeast(pv, [3]int{0, 1, 7}) {
		t.Skip("needs privvy 0.1.7+")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<!doctype html><title>Form</title>
<form id=f><label>Password <input name=pw type=password></label><button>Go</button></form><p id=m></p>
<script>f.onsubmit=function(e){e.preventDefault();m.textContent='Got it: '+this.pw.value.length+' characters'}</script>`), 0o644)
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")
	c := startMCP(t)
	c.tool("lane_start", map[string]any{"name": "form", "dir": dir, "command": `"` + self + `"`})
	text, isErr := c.tool("act", map[string]any{"target": "form", "steps": []map[string]any{
		{"type": "hunter2-very-secret", "into": "Password"}, {"click": "Go"}, {"click": "No such button"},
	}})
	if isErr || !strings.Contains(text, "Got it: 19 characters") || !strings.Contains(text, `FAIL nothing to click matching "No such button"`) {
		t.Fatalf("act:\n%s", text)
	}
	rep, _ := c.tool("lane_report", map[string]any{"name": "form"})
	if strings.Contains(text, "hunter2") || strings.Contains(rep, "hunter2") {
		t.Fatalf("what was typed must not come back:\n%s\n%s", text, rep)
	}
	if !strings.Contains(rep, "type into Password") {
		t.Fatalf("record:\n%s", rep)
	}
}
