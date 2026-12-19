package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// verify: tests + look + commit + stop in one call; nothing that failed is committed.
func TestVerify(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<!doctype html><title>Shop</title><h1>Shop</h1>"), 0o644)
	os.WriteFile(filepath.Join(repo, "test.sh"), []byte("#!/bin/sh\ngrep -q Cart index.html || { echo 'no cart in index.html'; exit 1; }\n"), 0o755)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-qm", "base")
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")
	pv := privvyPath()
	shots := pv != "" && privvyAtLeast(pv, [3]int{0, 1, 4})
	c := startMCP(t)
	t.Setenv("GIT_AUTHOR_NAME", "a")
	t.Setenv("GIT_AUTHOR_EMAIL", "a@b")
	t.Setenv("GIT_COMMITTER_NAME", "a")
	t.Setenv("GIT_COMMITTER_EMAIL", "a@b")
	if text, isErr := c.tool("lane_start", map[string]any{"name": "cart", "dir": repo, "branch": "lane/cart", "command": `"` + self + `"`}); isErr {
		t.Fatal(text)
	}
	var path string
	for _, l := range agents()[0].Lanes {
		path = l.Path
	}
	if path == "" {
		t.Fatal("no lane path")
	}

	// A failing test: listed, not committed.
	os.WriteFile(filepath.Join(path, "index.html"), []byte("<!doctype html><title>Shop</title><h1>Shop</h1><p>Basket</p>"), 0o644)
	text, isErr := c.tool("verify", map[string]any{"name": "cart", "test": "./test.sh", "commit": "Add cart", "stop": true})
	if isErr || !strings.Contains(text, "✗ cart") || !strings.Contains(text, "no cart in index.html") || !strings.Contains(text, "not committed") {
		t.Fatalf("failing verify:\n%s", text)
	}
	if out, _ := git(repo, "log", "--oneline", "lane/cart"); strings.Contains(out, "Add cart") {
		t.Fatal("committed a failing lane")
	}
	if shots && !strings.Contains(text, "phone") {
		t.Fatalf("no look results:\n%s", text)
	}

	// Fixed: committed and stopped, in the same call.
	os.WriteFile(filepath.Join(path, "index.html"), []byte("<!doctype html><title>Shop</title><h1>Shop</h1><p>Cart: 0</p>"), 0o644)
	text, isErr = c.tool("verify", map[string]any{"name": "cart", "test": "./test.sh", "commit": "Add cart", "stop": true})
	if isErr || !strings.Contains(text, "✓ cart") || !strings.Contains(text, "committed") || !strings.Contains(text, "stopped") {
		t.Fatalf("passing verify:\n%s", text)
	}
	if out, _ := git(repo, "log", "--oneline", "lane/cart"); !strings.Contains(out, "Add cart") {
		t.Fatalf("not committed: %s", out)
	}
	if out, _ := git(repo, "log", "--oneline", "main"); strings.Contains(out, "Add cart") {
		t.Fatal("main must not change")
	}
	if _, isErr := c.tool("verify", map[string]any{"name": "cart"}); !isErr {
		t.Fatal("the lane should be stopped")
	}
}
