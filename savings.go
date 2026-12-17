package main

// The savings receipt: what `localplace mcp` did for the agent, measured on
// this machine and kept on this machine. Nothing here is ever sent anywhere.
//
// For each tool it counts:
//   - calls:   how many times the agent called it
//   - actions: things done inside those calls (commands run, pages checked)
//   - read:    tokens of raw material localplace went through (full command
//              output, page reports) to answer
//   - sent:    tokens it actually returned to the agent
//
// Tokens are estimated: text is bytes/4, images are width*height/750.

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

func init() {
	subcommands["savings"] = cmdSavings
}

type toolMeter struct {
	Calls   int   `json:"calls"`
	Actions int   `json:"actions"`
	Read    int64 `json:"read"`
	Sent    int64 `json:"sent"`
}

func (t *toolMeter) add(o toolMeter) {
	t.Calls += o.Calls
	t.Actions += o.Actions
	t.Read += o.Read
	t.Sent += o.Sent
}

// held is what localplace read but did not make the agent read.
func (t toolMeter) held() int64 {
	if t.Read > t.Sent {
		return t.Read - t.Sent
	}
	return 0
}

type meter struct {
	mu    sync.Mutex
	start time.Time
	tools map[string]*toolMeter
}

func newMeter() *meter { return &meter{start: time.Now(), tools: map[string]*toolMeter{}} }

func (m *meter) get(name string) *toolMeter {
	t := m.tools[name]
	if t == nil {
		t = &toolMeter{}
		m.tools[name] = t
	}
	return t
}

// call records one finished tool call and what it returned.
func (m *meter) call(name string, content []map[string]any) {
	var sent int64
	for _, c := range content {
		switch c["type"] {
		case "text":
			s, _ := c["text"].(string)
			sent += textTokens(len(s))
		case "image":
			if d, ok := c["data"].(string); ok && len(d) >= 32 {
				head, _ := base64.StdEncoding.DecodeString(d[:32])
				sent += imageTokens(head)
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.get(name)
	t.Calls++
	t.Sent += sent
	m.persist()
}

// did records actions done and bytes of raw material read inside a call.
func (m *meter) did(name string, actions int, readBytes int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.get(name)
	t.Actions += actions
	t.Read += textTokens(int(readBytes))
}

// readImage counts an image localplace looked at (sent or not).
func (m *meter) readImage(name string, png []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.get(name).Read += imageTokens(png)
}

func textTokens(n int) int64 { return int64((n + 3) / 4) }

// imageTokens estimates an image's cost from its PNG size: width*height/750,
// after the model scales the long edge down to 1568.
func imageTokens(png []byte) int64 {
	if len(png) < 24 || string(png[1:4]) != "PNG" {
		return 0
	}
	w := float64(binary.BigEndian.Uint32(png[16:20]))
	h := float64(binary.BigEndian.Uint32(png[20:24]))
	if long := max(w, h); long > 1568 {
		w, h = w*1568/long, h*1568/long
	}
	return int64(w * h / 750)
}

type savingsRecord struct {
	When    time.Time             `json:"when"`
	Seconds int                   `json:"seconds"`
	Tools   map[string]*toolMeter `json:"tools"`
}

// One small file per session, rewritten after every call: agents often kill
// the MCP server instead of letting it exit, so nothing waits for the end.
func savingsDir() string { return filepath.Join(configDir(), "savings") }

// persist writes this session's receipt; m.mu must be held.
func (m *meter) persist() {
	if len(m.tools) == 0 {
		return
	}
	rec := savingsRecord{When: m.start, Seconds: int(time.Since(m.start).Seconds()), Tools: m.tools}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	os.MkdirAll(savingsDir(), 0o700)
	path := filepath.Join(savingsDir(), m.start.UTC().Format("20060102-150405.000000000")+".json")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

// save writes the receipt one last time and prints it on stderr (stdout
// belongs to the protocol).
func (m *meter) save() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.tools) == 0 {
		return
	}
	m.persist()
	fmt.Fprint(os.Stderr, receipt("this session", 1, m.tools))
}

func receipt(title string, sessions int, tools map[string]*toolMeter) string {
	var total toolMeter
	var held int64 // per tool: one tool's sending doesn't cancel another's holding back
	names := make([]string, 0, len(tools))
	for n, t := range tools {
		total.add(*t)
		held += t.held()
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return tools[names[i]].held() > tools[names[j]].held() })
	var b strings.Builder
	fmt.Fprintf(&b, "\nlocalplace savings (%s", title)
	if sessions > 1 {
		fmt.Fprintf(&b, ", %d sessions", sessions)
	}
	fmt.Fprintf(&b, ")\n\n  %-15s %6s %8s %10s %10s %10s\n", "tool", "calls", "actions", "read", "sent", "held back")
	for _, n := range names {
		t := tools[n]
		fmt.Fprintf(&b, "  %-15s %6d %8d %10s %10s %10s\n", n, t.Calls, t.Actions, tok(t.Read), tok(t.Sent), tok(t.held()))
	}
	fmt.Fprintf(&b, "  %-15s %6d %8d %10s %10s %10s\n\n", "total", total.Calls, total.Actions, tok(total.Read), tok(total.Sent), tok(held))
	if total.Actions > total.Calls {
		fmt.Fprintf(&b, "  %d actions in %d calls: %d fewer round trips for the agent.\n", total.Actions, total.Calls, total.Actions-total.Calls)
	}
	if held > 0 {
		fmt.Fprintf(&b, "  %s tokens localplace read so the agent didn't have to.\n", tok(held))
	}
	b.WriteString("  Tokens are estimates. This receipt stays on this computer.\n")
	return b.String()
}

func tok(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%dK", n/1000)
	case n >= 1000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func loadSavings() ([]savingsRecord, error) {
	files, err := filepath.Glob(filepath.Join(savingsDir(), "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files) // names are start times
	var recs []savingsRecord
	for _, f := range files {
		var r savingsRecord
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &r) == nil {
			recs = append(recs, r)
		}
	}
	return recs, nil
}

func cmdSavings(args []string) {
	if len(args) > 0 && args[0] == "reset" {
		os.RemoveAll(savingsDir())
		fmt.Println("Savings receipt cleared.")
		return
	}
	recs, err := loadSavings()
	if err != nil || len(recs) == 0 {
		fmt.Println("No savings yet. They are counted when an AI agent uses `localplace mcp`.")
		return
	}
	all := map[string]*toolMeter{}
	for _, r := range recs {
		for n, t := range r.Tools {
			if all[n] == nil {
				all[n] = &toolMeter{}
			}
			all[n].add(*t)
		}
	}
	fmt.Print(receipt("since "+recs[0].When.Format("Jan 2"), len(recs), all))
	last := recs[len(recs)-1]
	fmt.Print(receipt("last session, "+last.When.Format("Jan 2 15:04"), 1, last.Tools))
	fmt.Printf("\nKept in %s. `localplace savings reset` clears it.\n", savingsDir())
}
