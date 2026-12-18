package main

// The privvy tools: an AI agent uses a real privvy window the way Claude uses
// Chrome. Open pages in tabs, click, type, press keys, read the page and its
// controls, see console errors and failed requests, take a screenshot. The
// person watches it happen: the window says an AI agent can use it and marks
// the tabs it used. It's private like any privvy window (nothing saved), and
// it closes when the agent's session ends.
//
// privvy (0.1.14+, macOS) serves the commands on 127.0.0.1 with a token it
// writes to a file only this session reads (privvy --control).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type browserCtl struct {
	mu    sync.Mutex
	cmd   *exec.Cmd
	done  chan struct{}
	dir   string
	port  int
	token string
}

var browserHTTP = &http.Client{Timeout: 75 * time.Second}

func (b *browserCtl) running() bool {
	if b.cmd == nil {
		return false
	}
	select {
	case <-b.done:
		return false
	default:
		return true
	}
}

// start opens the agent's privvy window at start (a URL, or nothing).
func (b *browserCtl) start(start string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("the privvy tools run on macOS for now (Windows is next). On Windows, use look and act")
	}
	pv := privvyPath()
	if pv == "" {
		return fmt.Errorf("the privvy tools use privvy. %s", privvyMissing)
	}
	if !privvyAtLeast(pv, [3]int{0, 1, 14}) {
		return errors.New("the privvy tools need privvy 0.1.14 or newer. Update localplace (it comes with privvy): https://localplace.dev/#install")
	}
	dir, err := os.MkdirTemp("", "localplace-privvy-")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "control.json")
	args := []string{"--control", file}
	if start != "" {
		args = append(args, start)
	}
	cmd := exec.Command(pv, args...)
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("could not start privvy: %w", err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done); os.RemoveAll(dir) }()
	for i := 0; i < 100; i++ {
		var info struct {
			Port  int    `json:"port"`
			Token string `json:"token"`
		}
		if raw, err := os.ReadFile(file); err == nil && json.Unmarshal(raw, &info) == nil && info.Port > 0 {
			b.cmd, b.done, b.dir, b.port, b.token = cmd, done, dir, info.Port, info.Token
			return nil
		}
		select {
		case <-done:
			return errors.New("privvy closed while starting")
		case <-time.After(100 * time.Millisecond):
		}
	}
	cmd.Process.Kill()
	return errors.New("privvy didn't start in 10 seconds")
}

func (b *browserCtl) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running() {
		b.cmd.Process.Kill()
	}
}

// do sends one command to the window and returns its answer.
func (b *browserCtl) do(cmd map[string]any) (map[string]any, error) {
	if !b.running() {
		return nil, errors.New("the privvy window is closed: privvy_open opens it again")
	}
	body, _ := json.Marshal(cmd)
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/do", b.port), bytes.NewReader(body))
	req.Header.Set("X-Privvy-Token", b.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := browserHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("privvy didn't answer: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil, fmt.Errorf("privvy: %s", strings.TrimSpace(string(raw)))
	}
	if e, ok := out["error"].(string); ok && e != "" {
		return nil, errors.New(e)
	}
	return out, nil
}

// pageSummary is what the agent sees after most actions: where it is, the
// page's text (short) and the things it can click or type into.
func pageSummary(b *browserCtl, tab any, max int) string {
	r, err := b.do(map[string]any{"op": "read", "tab": tab, "max": max})
	if err != nil {
		return "(couldn't read the page: " + err.Error() + ")"
	}
	p, _ := r["page"].(map[string]any)
	var sb strings.Builder
	fmt.Fprintf(&sb, "Tab %v: %v\n%v\n", r["tab"], r["title"], r["url"])
	if els, _ := p["elements"].([]any); len(els) > 0 {
		sb.WriteString("\nThings to click or type into (use their names in privvy_act):\n")
		for i, e := range els {
			if i >= 60 {
				fmt.Fprintf(&sb, "- … %d more\n", len(els)-60)
				break
			}
			m, _ := e.(map[string]any)
			line := fmt.Sprintf("- %v %q", m["kind"], m["name"])
			if v, ok := m["value"].(string); ok && v != "" {
				line += fmt.Sprintf(" = %q", v)
			}
			if c, ok := m["checked"].(bool); ok {
				line += fmt.Sprintf(" (checked: %v)", c)
			}
			if h, ok := m["href"].(string); ok && h != "" {
				line += " → " + h
			}
			if d, _ := m["disabled"].(bool); d {
				line += " (disabled)"
			}
			sb.WriteString(line + "\n")
		}
	}
	if t, _ := p["text"].(string); t != "" {
		sb.WriteString("\nPage text:\n" + t)
		if tr, _ := p["truncated"].(bool); tr {
			sb.WriteString("\n… (more: privvy_read with a larger max)")
		}
	}
	return sb.String()
}

func (s *mcpServer) browserReady(start string) (fresh bool, err error) {
	if s.browser == nil {
		s.browser = &browserCtl{}
	}
	if s.browser.running() {
		return false, nil
	}
	return true, s.browser.start(start)
}

// browserURL turns a lane name, port or address into a URL.
func (s *mcpServer) browserURL(target, path string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", nil
	}
	if strings.Contains(target, "://") || strings.Contains(target, ".") && !strings.HasPrefix(target, "localhost") {
		return target, nil
	}
	port, _, err := s.resolve(target)
	if err != nil {
		return "", err
	}
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return fmt.Sprintf("http://localhost:%d%s", port, path), nil
}

func (s *mcpServer) toolPrivvyOpen(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		URL    string
		Target string
		Path   string
		NewTab bool `json:"new_tab"`
	}](args)
	if err != nil {
		return "", err
	}
	u := a.URL
	if u == "" {
		if u, err = s.browserURL(a.Target, a.Path); err != nil {
			return "", err
		}
	}
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	fresh, err := s.browserReady(u)
	if err != nil {
		return "", err
	}
	var tab any
	switch {
	case fresh:
		time.Sleep(300 * time.Millisecond)
		if u != "" { // the first page is loading: wait for it
			s.browser.do(map[string]any{"op": "step", "step": map[string]any{"wait": 1}})
		}
	case a.NewTab || u == "":
		r, err := s.browser.do(map[string]any{"op": "open", "url": u})
		if err != nil {
			return "", err
		}
		tab = r["tab"]
	default:
		r, err := s.browser.do(map[string]any{"op": "navigate", "url": u})
		if err != nil {
			return "", err
		}
		tab = r["tab"]
	}
	return pageSummary(s.browser, tab, 3000), nil
}

func (s *mcpServer) toolPrivvyTabs(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		Select int
		Close  int
	}](args)
	if err != nil {
		return "", err
	}
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	if s.browser == nil || !s.browser.running() {
		return "No privvy window yet: privvy_open opens one.", nil
	}
	if a.Select > 0 {
		if _, err := s.browser.do(map[string]any{"op": "select", "tab": a.Select}); err != nil {
			return "", err
		}
	}
	if a.Close > 0 {
		if _, err := s.browser.do(map[string]any{"op": "close", "tab": a.Close}); err != nil {
			return "", err
		}
		if !s.browser.running() {
			return "Closed the last tab, so the window closed.", nil
		}
	}
	r, err := s.browser.do(map[string]any{"op": "tabs"})
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	tabs, _ := r["tabs"].([]any)
	for _, t := range tabs {
		m, _ := t.(map[string]any)
		mark := " "
		if on, _ := m["active"].(float64); on != 0 {
			mark = "*"
		}
		fmt.Fprintf(&sb, "%s tab %v: %v (%v)\n", mark, m["tab"], m["title"], m["url"])
	}
	return "Tabs in the privvy window (* = showing):\n" + sb.String(), nil
}

// The steps privvy_act takes: the page ones run in the page (as act does),
// the rest move the tab.
func (s *mcpServer) toolPrivvyAct(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		Tab   int
		Steps []map[string]any
	}](args)
	if err != nil {
		return "", err
	}
	if len(a.Steps) == 0 {
		return "", errors.New(`steps is required, e.g. [{"type":"sam@example.com","into":"Email"},{"click":"Sign up"},{"wait":"Welcome"}]`)
	}
	if len(a.Steps) > maxActSteps {
		return "", fmt.Errorf("at most %d steps at once", maxActSteps)
	}
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	if s.browser == nil || !s.browser.running() {
		return "", errors.New("no privvy window yet: privvy_open opens one")
	}
	var tab any
	if a.Tab > 0 {
		tab = a.Tab
	}
	var log strings.Builder
	for i, st := range a.Steps {
		var r map[string]any
		var err error
		switch {
		case st["navigate"] != nil:
			u, _ := st["navigate"].(string)
			if u, err = s.browserURL(u, ""); err == nil {
				r, err = s.browser.do(map[string]any{"op": "navigate", "tab": tab, "url": u})
			}
		case st["back"] != nil, st["forward"] != nil, st["reload"] != nil:
			op := "reload"
			if st["back"] != nil {
				op = "back"
			} else if st["forward"] != nil {
				op = "forward"
			}
			r, err = s.browser.do(map[string]any{"op": op, "tab": tab})
		case st["js"] != nil:
			r, err = s.browser.do(map[string]any{"op": "eval", "tab": tab, "js": st["js"]})
			if err == nil {
				ev, _ := json.Marshal(r["eval"])
				fmt.Fprintf(&log, "%d. js → %s\n", i+1, ev)
				tab = r["tab"]
				continue
			}
		default:
			r, err = s.browser.do(map[string]any{"op": "step", "tab": tab, "step": st})
		}
		if err != nil {
			fmt.Fprintf(&log, "%d. failed: %v\n", i+1, err)
			break
		}
		tab = r["tab"]
		res, _ := r["result"].(map[string]any)
		if res != nil {
			if ok, _ := res["ok"].(bool); !ok {
				fmt.Fprintf(&log, "%d. failed: %v\n", i+1, res["error"])
				break
			}
			fmt.Fprintf(&log, "%d. %v\n", i+1, res["did"])
		} else {
			fmt.Fprintf(&log, "%d. now at %v\n", i+1, r["url"])
		}
	}
	return log.String() + "\n" + pageSummary(s.browser, tab, 2000), nil
}

func (s *mcpServer) toolPrivvyRead(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		Tab int
		Max int
	}](args)
	if err != nil {
		return "", err
	}
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	if s.browser == nil || !s.browser.running() {
		return "", errors.New("no privvy window yet: privvy_open opens one")
	}
	var tab any
	if a.Tab > 0 {
		tab = a.Tab
	}
	if a.Max <= 0 {
		a.Max = 12000
	}
	out := pageSummary(s.browser, tab, a.Max)
	if r, err := s.browser.do(map[string]any{"op": "problems", "tab": tab}); err == nil {
		p, _ := r["problems"].(map[string]any)
		var bits []string
		for _, k := range []string{"errors", "failed", "issues"} {
			if l, _ := p[k].([]any); len(l) > 0 {
				name := map[string]string{"errors": "Console errors", "failed": "Failed requests", "issues": "Layout problems"}[k]
				var lines []string
				for _, x := range l {
					lines = append(lines, fmt.Sprint(x))
				}
				bits = append(bits, name+":\n- "+strings.Join(lines, "\n- "))
			}
		}
		if len(bits) == 0 {
			out += "\n\nNo console errors, failed requests or layout problems."
		} else {
			out += "\n\n" + strings.Join(bits, "\n")
		}
	}
	return out, nil
}

func (s *mcpServer) toolPrivvyScreenshot(args json.RawMessage) ([]map[string]any, error) {
	a, err := parse[struct{ Tab int }](args)
	if err != nil {
		return nil, err
	}
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	if s.browser == nil || !s.browser.running() {
		return nil, errors.New("no privvy window yet: privvy_open opens one")
	}
	var tab any
	if a.Tab > 0 {
		tab = a.Tab
	}
	r, err := s.browser.do(map[string]any{"op": "screenshot", "tab": tab})
	if err != nil {
		return nil, err
	}
	png, _ := r["png"].(string)
	return []map[string]any{
		{"type": "text", "text": fmt.Sprintf("Tab %v: %v (%v)", r["tab"], r["title"], r["url"])},
		{"type": "image", "mimeType": "image/png", "data": png},
	}, nil
}
