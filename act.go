package main

// act: do things in a page the way a person would (click, type, press a
// key, scroll, wait), in a hidden clean privvy window, and get back what
// happened: each step's result, where the page ended up, its text, the same
// problems look reports, and a screenshot. Cheap for the agent: one call for
// a whole flow, text instead of pixels for most of it.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxActSteps = 30

func (s *mcpServer) toolAct(args json.RawMessage) ([]map[string]any, error) {
	a, err := parse[struct {
		Target string
		Path   string
		Size   string
		Steps  []map[string]any
	}](args)
	if err != nil {
		return nil, err
	}
	if len(a.Steps) == 0 {
		return nil, fmt.Errorf(`steps is required, e.g. [{"type":"sam@example.com","into":"Email"},{"click":"Sign up"}]`)
	}
	if len(a.Steps) > maxActSteps {
		return nil, fmt.Errorf("at most %d steps in one act", maxActSteps)
	}
	if a.Size == "" {
		a.Size = "phone"
	}
	sz, ok := lookSizes[strings.ToLower(a.Size)]
	if !ok {
		return nil, fmt.Errorf("size %q: use phone, tablet or desktop", a.Size)
	}
	if a.Path == "" {
		a.Path = "/"
	}
	if !strings.HasPrefix(a.Path, "/") {
		a.Path = "/" + a.Path
	}
	port, what, err := s.resolve(a.Target)
	if err != nil {
		return nil, err
	}
	pv := privvyPath()
	if pv == "" {
		return nil, fmt.Errorf("act runs in privvy. %s", privvyMissing)
	}
	if !privvyAtLeast(pv, [3]int{0, 1, 7}) {
		return nil, fmt.Errorf("act needs privvy 0.1.7 or newer. Update it (one line): https://localplace.dev/privvy/")
	}
	dir, err := os.MkdirTemp("", "localplace-act-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	stepsFile := filepath.Join(dir, "steps.json")
	b, _ := json.Marshal(a.Steps)
	if err := os.WriteFile(stepsFile, b, 0o600); err != nil {
		return nil, err
	}
	sh := takeLook(pv, dir, 0, what, fmt.Sprintf("http://localhost:%d%s", port, a.Path), sz, false, "--steps", stepsFile)
	if sh.png == nil && len(sh.rep.Steps) == 0 {
		return nil, fmt.Errorf("couldn't run the steps: %v", sh.err)
	}

	var out strings.Builder
	allOK := len(sh.rep.Steps) == len(a.Steps)
	fmt.Fprintf(&out, "%s%s at %s size:\n", what, a.Path, sz.name)
	for i, st := range sh.rep.Steps {
		if st.OK {
			fmt.Fprintf(&out, "  %d. ok   %s\n", i+1, st.Did)
		} else {
			allOK = false
			fmt.Fprintf(&out, "  %d. FAIL %s\n", i+1, st.Error)
		}
	}
	if n := len(sh.rep.Steps); n < len(a.Steps) {
		fmt.Fprintf(&out, "  (steps %d-%d didn't run: the page stopped answering)\n", n+1, len(a.Steps))
	}
	fmt.Fprintf(&out, "Ended at %s", sh.rep.URL)
	if sh.rep.Title != "" {
		fmt.Fprintf(&out, " (%q)", sh.rep.Title)
	}
	out.WriteString("\n")
	if t := strings.TrimSpace(sh.rep.Text); t != "" {
		fmt.Fprintf(&out, "\nPage text:\n%s\n", t)
	}
	problems := sh.problems()
	if !sh.clean() {
		fmt.Fprintf(&out, "\nProblems: %s\n", problems)
	}

	s.meter.did("act", len(a.Steps), int64(sh.repBytes))
	if l := s.lab.lane(a.Target); l != nil {
		// What was typed never goes in the record (co-testers and the
		// dashboard see it): only where it went.
		var did []string
		for _, st := range a.Steps {
			switch {
			case st["type"] != nil:
				into, _ := st["into"].(string)
				did = append(did, "type into "+orDash(into, "the focused field"))
			case st["click"] != nil:
				did = append(did, fmt.Sprintf("click %v", st["click"]))
			case st["press"] != nil:
				did = append(did, fmt.Sprintf("press %v", st["press"]))
			case st["scroll"] != nil:
				did = append(did, fmt.Sprintf("scroll %v", st["scroll"]))
			case st["wait"] != nil:
				did = append(did, "wait")
			}
		}
		n := l.note("act", clip(strings.Join(did, ", "), 120), allOK && sh.clean(), 0, problems)
		if ts := tiles(sh.png, sz.height); len(ts) > 0 {
			l.keepShot(n, ts[0])
		}
	}
	content := []map[string]any{{"type": "text", "text": out.String()}}
	if ts := tiles(sh.png, sz.height); len(ts) > 0 {
		content = append(content, map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(ts[0])})
	}
	return content, nil
}
