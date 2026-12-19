package main

// Rules: your taste, written down once and applied by every agent. A rule
// is one line in the project's .localplace/rules.md (your file, next to
// decisions.md; commit it if you want it shared). You add rules in the app,
// from a "needs work" reason with one tick, or by accepting one an agent
// suggested from your past decisions. Agents read them (rules, brief),
// check each version against them, and say how in lane_ready; the inbox
// card shows it. Agents can suggest rules; only you add them.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const rulesFile = ".localplace/rules.md"

func readRules(root string) []string {
	b, err := os.ReadFile(filepath.Join(root, rulesFile))
	if err != nil {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "- ") {
			if r := strings.TrimSpace(ln[2:]); r != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

func writeRules(root string, rules []string) error {
	var b strings.Builder
	b.WriteString("# Rules\n\nYour rules for this project. AI agents using localplace check every version against them.\n\n")
	for _, r := range rules {
		b.WriteString("- " + r + "\n")
	}
	path := filepath.Join(root, rulesFile)
	os.MkdirAll(filepath.Dir(path), 0o755)
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func addRule(root, text string) error {
	text = strings.Join(strings.Fields(cleanText(text, 300)), " ")
	if text == "" {
		return errors.New("say the rule first")
	}
	rules := readRules(root)
	for _, r := range rules {
		if strings.EqualFold(r, text) {
			return nil
		}
	}
	return writeRules(root, append(rules, text))
}

func removeRule(root, text string) error {
	rules := readRules(root)
	out := rules[:0]
	for _, r := range rules {
		if r != text {
			out = append(out, r)
		}
	}
	return writeRules(root, out)
}

// Suggestions from agents wait for you in the app.
type ruleSuggestion struct {
	ID   string `json:"id"`
	Root string `json:"root"`
	Text string `json:"text"`
	Why  string `json:"why"`
	By   string `json:"by"`
	At   int64  `json:"at"`
}

func suggestionsPath() string { return filepath.Join(configDir(), "rule-suggestions.json") }

func loadSuggestions() []ruleSuggestion {
	var s []ruleSuggestion
	b, _ := os.ReadFile(suggestionsPath())
	json.Unmarshal(b, &s)
	return s
}

func saveSuggestions(s []ruleSuggestion) error {
	os.MkdirAll(configDir(), 0o700)
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(suggestionsPath(), b, 0o600)
}

func suggestRule(root, text, why, by string) error {
	askMu.Lock()
	defer askMu.Unlock()
	s := loadSuggestions()
	for _, x := range s {
		if x.Root == root && strings.EqualFold(x.Text, text) {
			return nil
		}
	}
	if len(s) >= 50 {
		return errors.New("too many suggestions waiting; the user hasn't looked at them yet")
	}
	s = append(s, ruleSuggestion{ID: fmt.Sprintf("%x", time.Now().UnixNano()), Root: root, Text: text, Why: why, By: by, At: time.Now().UnixMilli()})
	return saveSuggestions(s)
}

// answerSuggestion accepts (adds the rule) or dismisses a suggestion.
func answerSuggestion(id string, accept bool) error {
	askMu.Lock()
	s := loadSuggestions()
	var hit *ruleSuggestion
	out := s[:0]
	for i := range s {
		if s[i].ID == id {
			x := s[i]
			hit = &x
			continue
		}
		out = append(out, s[i])
	}
	err := saveSuggestions(out)
	askMu.Unlock()
	if hit == nil {
		return errors.New("that suggestion is gone")
	}
	if err != nil {
		return err
	}
	if accept {
		return addRule(hit.Root, hit.Text)
	}
	return nil
}

func (s *mcpServer) toolRules(json.RawMessage) (string, error) {
	var b strings.Builder
	seen := map[string]bool{}
	for _, root := range s.roots() {
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		rules := readRules(root)
		if len(rules) == 0 {
			continue
		}
		fmt.Fprintf(&b, "Rules for %s (%s):\n", filepath.Base(root), filepath.Join(root, rulesFile))
		for i, r := range rules {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, r)
		}
	}
	if b.Len() == 0 {
		return "No rules yet for this project. The user adds them in the localplace app. If their decisions show a pattern, suggest one with rule_suggest.", nil
	}
	return b.String() + "\nCheck every version against each rule, and say how in lane_ready (rules).", nil
}

func (s *mcpServer) toolRuleSuggest(args json.RawMessage) (string, error) {
	a, err := parse[struct{ Text, Why, Dir string }](args)
	if err != nil {
		return "", err
	}
	text, why := cleanText(a.Text, 300), cleanText(a.Why, 500)
	if text == "" || why == "" {
		return "", errors.New("text and why are required: the rule in one line, and which decisions it comes from")
	}
	dir := a.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if err := suggestRule(repoRoot(dir), text, why, s.clientName()); err != nil {
		return "", err
	}
	return "Suggested. The user sees it in the localplace app and decides whether it becomes a rule.", nil
}
