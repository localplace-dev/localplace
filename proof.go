package main

// Proof: what comes with a version to the inbox, so you judge outcomes
// without reading every line. The latest result of each test, the files it
// changed, the newest screenshot the agent took, how it says it meets your
// rules, and what it touches that deserves a closer look (risk). Risk is
// read from the changed files' paths: payments, sign-in, data, secrets,
// deploys, dependencies. It's a pointer for your attention, not a verdict.

import (
	"regexp"
	"sort"
	"strings"
)

type proofTest struct {
	Kind string `json:"kind"`
	What string `json:"what"`
	OK   bool   `json:"ok"`
	Rev  string `json:"rev"`
}

type proof struct {
	Tests  []proofTest `json:"tests"`
	Files  []string    `json:"files"`
	Risk   []string    `json:"risk"`
	Shot   int         `json:"shot,omitempty"` // a live lane's newest screenshot (record step)
	Rules  []string    `json:"rules,omitempty"`
	RuleOf int         `json:"ruleOf"` // the project's rules when it was marked ready
}

var riskAreas = []struct {
	name string
	re   *regexp.Regexp
}{
	{"payments", regexp.MustCompile(`stripe|payment|checkout|billing|invoice|subscription|paypal`)},
	{"sign-in and accounts", regexp.MustCompile(`auth|login|signin|sign-in|signup|session|password|oauth|jwt|account`)},
	{"data and migrations", regexp.MustCompile(`migrat|schema|\.sql$|prisma|/db/|^db/|database|seed`)},
	{"secrets and config", regexp.MustCompile(`(^|/)\.env|secret|credential|(^|/)config/|\.pem$|\.key$`)},
	{"deploys and CI", regexp.MustCompile(`\.github/workflows|dockerfile|docker-compose|deploy|vercel\.json|netlify\.toml|fly\.toml|\.tf$|k8s|helm`)},
	{"dependencies", regexp.MustCompile(`(^|/)(package\.json|package-lock\.json|pnpm-lock\.yaml|yarn\.lock|go\.mod|go\.sum|requirements[^/]*\.txt|pyproject\.toml|poetry\.lock|gemfile(\.lock)?|cargo\.(toml|lock))$`)},
}

func riskOf(files []string) []string {
	hit := map[string]bool{}
	for _, f := range files {
		lf := strings.ToLower(f)
		for _, a := range riskAreas {
			if a.re.MatchString(lf) {
				hit[a.name] = true
			}
		}
	}
	out := []string{}
	for _, a := range riskAreas { // in a fixed order
		if hit[a.name] {
			out = append(out, a.name)
		}
	}
	return out
}

// changedFiles lists what the lane changed since it started.
func (l *lane) changedFiles() []string {
	if l.worktree == "" || l.base == "" {
		return nil
	}
	git(l.worktree, "add", "-A", "-N")
	out, err := git(l.worktree, "diff", "--name-only", l.base)
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	files := strings.Split(strings.TrimSpace(out), "\n")
	sort.Strings(files)
	return files
}

// proofNow gathers a lane's proof.
func (l *lane) proofNow() *proof {
	p := &proof{Tests: []proofTest{}, Files: l.changedFiles()}
	if p.Files == nil {
		p.Files = []string{}
	}
	p.Risk = riskOf(p.Files)
	if len(p.Files) > 40 {
		p.Files = append(p.Files[:40], "…")
	}
	rec := l.record()
	for _, it := range latest(rec) {
		if len(p.Tests) < 12 {
			p.Tests = append(p.Tests, proofTest{Kind: it.Kind, What: cleanText(it.What, 120), OK: it.OK, Rev: it.Rev})
		}
	}
	for i := len(rec) - 1; i >= 0; i-- {
		if rec[i].Shot {
			p.Shot = rec[i].N
			break
		}
	}
	l.mu.Lock()
	p.Rules = append([]string(nil), l.ruleChecks...)
	l.mu.Unlock()
	p.RuleOf = len(readRules(l.root()))
	return p
}
