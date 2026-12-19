package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRulesProofRiskReviews(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	repo, _ := filepath.EvalSymlinks(t.TempDir()) // as lanes see it (macOS: /var is /private/var)
	run(t, repo, "git", "init", "-q", "-b", "main")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	os.WriteFile(filepath.Join(repo, "index.html"), []byte("<h1>v1</h1>\n"), 0o644)
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-qm", "v1")
	self, _ := os.Executable()
	t.Setenv("LOCALPLACE_TEST_SERVE", "1")
	cmd := `"` + self + `"`

	// Your rules.
	if err := addRule(repo, "Products stay above the fold on phones"); err != nil {
		t.Fatal(err)
	}
	addRule(repo, "products stay above the fold on phones") // no duplicates
	if rs := readRules(repo); len(rs) != 1 {
		t.Fatalf("rules: %q", rs)
	}

	// Agent 1 builds a version that touches payments.
	a1 := startMCPHere(t)
	a1.tool("lane_start", map[string]any{"name": "pay", "branch": "lane/pay", "dir": repo, "command": cmd})
	if text, _ := a1.tool("rules", map[string]any{}); !strings.Contains(text, "above the fold") {
		t.Fatalf("rules tool: %s", text)
	}
	if text, _ := a1.tool("brief", map[string]any{}); !strings.Contains(text, "above the fold") {
		t.Fatalf("brief should carry the rules: %s", text)
	}
	var wt string
	for _, a := range agents() {
		for _, l := range a.Lanes {
			if l.Name == "pay" {
				wt = l.Path
			}
		}
	}
	os.MkdirAll(filepath.Join(wt, "src"), 0o755)
	os.WriteFile(filepath.Join(wt, "src", "stripe-checkout.js"), []byte("// pay\n"), 0o644)
	a1.tool("lane_commit", map[string]any{"name": "pay", "message": "pay"})
	if text, _ := a1.tool("lane_ready", map[string]any{"name": "pay", "summary": "Apple Pay button"}); !strings.Contains(text, "didn't say how this version meets them") {
		t.Fatalf("should be nudged about rules: %s", text)
	}
	a1.tool("lane_ready", map[string]any{"name": "pay", "summary": "Apple Pay button", "rules": []string{"1. Above the fold: checked at 390px"}})

	var pay *dashLane
	for _, a := range agents() {
		for i := range a.Lanes {
			if a.Lanes[i].Name == "pay" {
				pay = &a.Lanes[i]
			}
		}
	}
	if pay == nil || pay.Proof == nil || !slices.Contains(pay.Proof.Risk, "payments") || !slices.Contains(pay.Proof.Files, "src/stripe-checkout.js") ||
		len(pay.Proof.Rules) != 1 || pay.Proof.RuleOf != 1 {
		t.Fatalf("proof: %+v", pay.Proof)
	}
	if v, err := loadVersion(versionID(repo, "pay")); err != nil || v.Proof == nil || !slices.Contains(v.Proof.Risk, "payments") {
		t.Fatalf("saved proof: %v %+v", err, v)
	}

	// Agent 1 can't review its own; agent 2 can.
	if _, isErr := a1.tool("version_review", map[string]any{"name": "pay", "verdict": "good", "notes": "fine"}); !isErr {
		t.Fatal("no reviewing your own version")
	}
	a2 := startMCPHere(t)
	a2.tool("lane_start", map[string]any{"name": "other", "branch": "lane/other", "dir": repo, "command": cmd})
	if text, _ := a2.tool("versions", map[string]any{}); !strings.Contains(text, "pay") || !strings.Contains(text, "another agent's") {
		t.Fatalf("versions: %s", text)
	}
	if _, isErr := a2.tool("version_review", map[string]any{"name": "pay", "verdict": "meh", "notes": "x"}); !isErr {
		t.Fatal("verdict is checked")
	}
	if text, isErr := a2.tool("version_review", map[string]any{"name": "pay", "verdict": "concern", "notes": "No error shown when the card is declined"}); isErr {
		t.Fatal(text)
	}
	if rv := loadReviews(versionID(repo, "pay")); len(rv) != 1 || rv[0].Verdict != "concern" || rv[0].By == "" {
		t.Fatalf("review: %+v", rv)
	}
	if text, _ := a2.tool("versions", map[string]any{}); !strings.Contains(text, "reviewed by") {
		t.Fatalf("versions should show the review: %s", text)
	}

	// Suggestions wait for you.
	if text, isErr := a2.tool("rule_suggest", map[string]any{"text": "Show an error when a payment fails", "why": "pay was sent back for it", "dir": repo}); isErr {
		t.Fatal(text)
	}
	sg := loadSuggestions()
	if len(sg) != 1 || len(readRules(repo)) != 1 {
		t.Fatal("a suggestion isn't a rule until you say so")
	}
	if err := answerSuggestion(sg[0].ID, true); err != nil || len(readRules(repo)) != 2 || len(loadSuggestions()) != 0 {
		t.Fatalf("accept: %v %q", err, readRules(repo))
	}

	// Your reason becomes a rule; reviews go when you decide. (Both test
	// sessions share one pid, so one live file: end agent 2, let 1's return.)
	a2.end()
	deadline := time.Now().Add(8 * time.Second)
	for laneAct(pay.Port, "x", "", false) != nil && time.Now().Before(deadline) {
		if found := func() bool {
			for _, a := range agents() {
				for _, l := range a.Lanes {
					if l.Port == pay.Port {
						return true
					}
				}
			}
			return false
		}(); found {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := laneAct(pay.Port, "needs-work", "Keep the total visible while paying", true); err != nil {
		t.Fatal(err)
	}
	if rs := readRules(repo); len(rs) != 3 || rs[2] != "Keep the total visible while paying" {
		t.Fatalf("reason as rule: %q", rs)
	}
	if len(loadReviews(versionID(repo, "pay"))) != 0 {
		t.Fatal("reviews go when you decide")
	}
	removeRule(repo, "Keep the total visible while paying")
	if len(readRules(repo)) != 2 {
		t.Fatal("remove")
	}
}

func TestRiskOf(t *testing.T) {
	got := riskOf([]string{"README.md", "app/api/auth/login.ts", "prisma/schema.prisma", ".env.example", "package.json", ".github/workflows/ci.yml", "pricing.html"})
	want := []string{"sign-in and accounts", "data and migrations", "secrets and config", "deploys and CI", "dependencies"}
	if !slices.Equal(got, want) {
		t.Fatalf("risk: %q", got)
	}
	if r := riskOf([]string{"index.html", "styles/pricing.css"}); len(r) != 0 {
		t.Fatalf("plain UI changes aren't risky: %q", r)
	}
}
