package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseEnv(t *testing.T) {
	got := parseEnv(strings.NewReader("# c\nexport A=1\nB=\"two words\"\nC='x'\nD=val # note\nbad line\n=nokey\n"))
	want := [][2]string{{"A", "1"}, {"B", "two words"}, {"C", "x"}, {"D", "val"}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %v != %v", i, got[i], want[i])
		}
	}
	if inside("../x") || inside("/etc/passwd") || !inside("data/dev.db") {
		t.Fatal("inside() is wrong")
	}
}

func TestSecretsAndLaneData(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>v1</h1>\n"), 0o644)
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env*\ndev.db\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	// Not in git: secrets and local data.
	os.WriteFile(filepath.Join(repo, ".env.lane"), []byte("API_KEY=sk_live_abc123secret\n"), 0o600)
	os.WriteFile(filepath.Join(repo, ".env"), []byte("DB_URL=postgres://me:hunter22@db/app\n"), 0o600)
	os.WriteFile(filepath.Join(repo, "dev.db"), []byte("rows-from-dev-db"), 0o644)
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")

	c := startMCP(t)
	if text, isErr := c.tool("lane_start", map[string]any{"name": "s", "branch": "lane/s", "dir": repo, "command": `"` + self + `"`,
		"env_file": ".env.lane", "copy": []string{"dev.db"}}); isErr {
		t.Fatalf("lane_start: %s", text)
	}
	cmd := "echo key=$API_KEY; cat dev.db; echo; echo db=postgres://me:hunter22@db/app"
	if runtime.GOOS == "windows" {
		cmd = "echo key=%API_KEY%& type dev.db& echo.& echo db=postgres://me:hunter22@db/app"
	}
	text, _ := c.tool("lane_run", map[string]any{"name": "s", "command": cmd})
	if strings.Contains(text, "sk_live_abc123secret") || strings.Contains(text, "hunter22") {
		t.Fatalf("a secret reached the agent:\n%s", text)
	}
	if !strings.Contains(text, "key=[secret:API_KEY]") || !strings.Contains(text, "db=[secret:DB_URL]") {
		t.Fatalf("secrets should show as [secret:NAME] (and the lane should have API_KEY):\n%s", text)
	}
	if !strings.Contains(text, "rows-from-dev-db") {
		t.Fatalf("dev.db should be copied into the lane:\n%s", text)
	}
	// The copy is the lane's own: the project's file is untouched by the lane.
	wt := filepath.Join(os.TempDir(), "localplace-lanes", laneFolder(repoRoot(repo), "s"))
	os.WriteFile(filepath.Join(wt, "dev.db"), []byte("changed in lane"), 0o644)
	if b, _ := os.ReadFile(filepath.Join(repo, "dev.db")); string(b) != "rows-from-dev-db" {
		t.Fatal("the lane's data must be its own copy")
	}
	if text, isErr := c.tool("lane_start", map[string]any{"name": "bad", "dir": repo, "command": `"` + self + `"`, "copy": []string{"../x"}}); !isErr {
		t.Fatalf("copy outside the project (or into a lane without its own checkout) must be refused: %s", text)
	}
}
