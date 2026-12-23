package main

// The agent's side of your apps: the list, and start/stop/restart/logs for
// the ones you've set up. An agent can't change how an app starts, or stop
// one localplace doesn't run.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var appWords = map[string]string{"up": "up", "starting": "starting", "silent": "running but not answering on its port",
	"crashed": "crashed", "blocked": "not running: its port is taken by", "off": "off"}

func appsText(list []*appInfo) string {
	if len(list) == 0 {
		return "Apps: none found yet.\n"
	}
	var b strings.Builder
	b.WriteString("Apps on this computer:\n")
	for _, a := range list {
		st := appWords[a.Status]
		if a.Status == "blocked" {
			st += " " + a.Blocker
		}
		if a.Status == "crashed" && a.Exit != "" {
			st += " (" + a.Exit + ")"
		}
		fmt.Fprintf(&b, "  %s  localhost:%d  %s  %s", a.Name, a.Port, st, a.Dir)
		if a.Branch != "" {
			fmt.Fprintf(&b, "  branch %s", a.Branch)
			if a.Changed > 0 {
				fmt.Fprintf(&b, " (%d uncommitted)", a.Changed)
			}
		}
		switch {
		case a.Leftover:
			b.WriteString("  [left over in a temporary folder]")
		case a.Service:
			b.WriteString("  [service]")
		case a.Confirmed && (a.Ours || a.Status != "up"):
			b.WriteString("  [app can start/stop it]")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// pickApp finds an app by name or port.
func pickApp(q string) (*appInfo, error) {
	q = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "localhost:"))
	var hits []*appInfo
	for _, a := range listApps() {
		if a.ID == q || strconv.Itoa(a.Port) == q || strings.EqualFold(a.Name, q) {
			hits = append(hits, a)
		}
	}
	switch len(hits) {
	case 0:
		return nil, fmt.Errorf("no app called %q (apps lists them)", q)
	case 1:
		return hits[0], nil
	}
	return nil, fmt.Errorf("%d apps match %q: use the port", len(hits), q)
}

func (s *mcpServer) toolApp(raw json.RawMessage) (string, error) {
	var in struct {
		Action string
		App    json.RawMessage // agents send a port as a number or as text
		Lines  int
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", err
	}
	a, err := pickApp(strings.Trim(string(in.App), `"`))
	if err != nil {
		return "", err
	}
	if in.Action != "logs" && !a.Confirmed {
		return "", fmt.Errorf("the user hasn't set how %s starts yet: ask them to do it under Apps in localplace", a.Name)
	}
	if (in.Action == "stop" || in.Action == "restart") && a.Status == "up" && !a.Ours {
		return "", fmt.Errorf("%s was started outside localplace, so only the user can stop it", a.Name)
	}
	hide := envRedactor(a.root)
	switch in.Action {
	case "logs":
		if in.Lines <= 0 || in.Lines > 400 {
			in.Lines = 60
		}
		out := fmt.Sprintf("No log for %s: localplace has one only for apps it started.", a.Name)
		if a.HasLog {
			out = appLogText(a.ID, in.Lines)
		}
		if es := pageErrs(a.ID); len(es) > 0 {
			out += "\n\nErrors in its page, last time the user had it open in privvy:\n"
			for _, e := range es {
				out += "  " + e.Kind + ": " + e.line() + "\n"
			}
		}
		return hide.Replace(out), nil
	case "stop":
		if err := stopApp(a.ID); err != nil {
			return "", err
		}
		return a.Name + " is stopped.", nil
	case "restart":
		if a.Ours {
			if err := stopApp(a.ID); err != nil {
				return "", err
			}
		}
	case "start":
		if a.Status == "up" {
			return fmt.Sprintf("%s is already up on localhost:%d.", a.Name, a.Port), nil
		}
	default:
		return "", errors.New("action is start, stop, restart or logs")
	}
	if err := runApp(a.ID, false); err != nil {
		return "", err
	}
	for i := 0; i < 90; i++ {
		time.Sleep(500 * time.Millisecond)
		dropAppCache()
		n := findApp(a.ID)
		if n == nil {
			break
		}
		if n.Status == "up" {
			return fmt.Sprintf("%s is up on localhost:%d.", a.Name, a.Port), nil
		}
		if n.Status == "crashed" {
			return "", fmt.Errorf("%s stopped before it answered (%s). End of its log:\n%s", a.Name, n.Exit, hide.Replace(appLogText(a.ID, 25)))
		}
	}
	return fmt.Sprintf("%s is running but nothing answers on localhost:%d yet. End of its log:\n%s", a.Name, a.Port, hide.Replace(appLogText(a.ID, 25))), nil
}

// envRedactor blanks the values in a project's .env files out of a log
// before an agent sees it.
func envRedactor(root string) *strings.Replacer {
	files, _ := filepath.Glob(filepath.Join(root, ".env*"))
	seen := map[string]string{}
	for _, p := range files {
		if strings.HasSuffix(p, ".example") || strings.HasSuffix(p, ".sample") {
			continue
		}
		if f, err := os.Open(p); err == nil {
			for _, kv := range parseEnv(f) {
				if len(kv[1]) >= minSecretLen {
					seen[kv[1]] = kv[0]
				}
			}
			f.Close()
		}
	}
	vals := make([]string, 0, len(seen))
	for v := range seen {
		vals = append(vals, v)
	}
	sort.Slice(vals, func(i, j int) bool { return len(vals[i]) > len(vals[j]) })
	var args []string
	for _, v := range vals {
		args = append(args, v, "[secret:"+seen[v]+"]")
	}
	return strings.NewReplacer(args...)
}
