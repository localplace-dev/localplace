package main

// What the dashboard shows besides shares: AI agent sessions and their lanes,
// the savings receipt, every paired device, Circuit (Pro), and the free
// version's limits. All of it is read from this computer.

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

// proCircuitInfo is filled in by Pro: Circuit's setup and live status.
var proCircuitInfo func() any

type agentInfo struct {
	Dir        string     `json:"dir"`
	Started    int64      `json:"started"` // unix ms
	PrivvyOpen bool       `json:"privvyOpen"`
	Lanes      []dashLane `json:"lanes"`
}

type savingsInfo struct {
	Sessions int    `json:"sessions"`
	Since    string `json:"since"`
	Calls    int    `json:"calls"`
	Actions  int    `json:"actions"`
	Read     string `json:"read"`
	Sent     string `json:"sent"`
	Held     string `json:"held"`
	Tools    []struct {
		Name  string `json:"name"`
		Calls int    `json:"calls"`
		Held  string `json:"held"`
	} `json:"tools"`
}

type pairedDevice struct {
	App      string `json:"app"`
	Port     int    `json:"port"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	IP       string `json:"ip"`
	LastSeen string `json:"lastSeen"`
	seen     time.Time
}

type limitsInfo struct {
	Lanes  int `json:"lanes"`  // 0 = no limit
	Privvy int `json:"privvy"` // lanes open in privvy at once
	Look   int `json:"look"`   // targets look checks at once
}

var dashClient = &http.Client{Timeout: 800 * time.Millisecond}

// agents asks every running `localplace mcp` session for its lanes.
func agents() []agentInfo {
	out := []agentInfo{}
	for _, raw := range readLive("agent") {
		var f struct {
			Dash    string    `json:"dash"`
			Dir     string    `json:"dir"`
			Started time.Time `json:"started"`
		}
		if json.Unmarshal(raw, &f) != nil || f.Dash == "" {
			continue
		}
		a := agentInfo{Dir: f.Dir, Started: f.Started.UnixMilli(), Lanes: []dashLane{}}
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.Dash, nil)
		if res, err := dashClient.Do(req); err == nil {
			var d struct {
				Lanes      []dashLane `json:"lanes"`
				PrivvyOpen bool       `json:"privvyOpen"`
			}
			if json.NewDecoder(res.Body).Decode(&d) == nil {
				a.Lanes, a.PrivvyOpen = d.Lanes, d.PrivvyOpen
			}
			res.Body.Close()
		}
		cancel()
		if a.Lanes == nil {
			a.Lanes = []dashLane{}
		}
		out = append(out, a)
	}
	return out
}

// lanePort reports whether port belongs to a lane of a running agent session.
func lanePort(port int) bool {
	for _, a := range agents() {
		for _, l := range a.Lanes {
			if l.Port == port {
				return true
			}
		}
	}
	return false
}

func savingsSummary() *savingsInfo {
	recs, _ := loadSavings()
	if len(recs) == 0 {
		return nil
	}
	all := map[string]*toolMeter{}
	var total toolMeter
	var held int64
	for _, r := range recs {
		for n, t := range r.Tools {
			if all[n] == nil {
				all[n] = &toolMeter{}
			}
			all[n].add(*t)
		}
	}
	s := &savingsInfo{Sessions: len(recs), Since: recs[0].When.Format("Jan 2")}
	names := make([]string, 0, len(all))
	for n, t := range all {
		total.add(*t)
		held += t.held()
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { // stable order, or the page redraws every poll
		if a, b := all[names[i]].Calls, all[names[j]].Calls; a != b {
			return a > b
		}
		return names[i] < names[j]
	})
	for _, n := range names {
		s.Tools = append(s.Tools, struct {
			Name  string `json:"name"`
			Calls int    `json:"calls"`
			Held  string `json:"held"`
		}{n, all[n].Calls, tok(all[n].held())})
	}
	s.Calls, s.Actions, s.Read, s.Sent, s.Held = total.Calls, total.Actions, tok(total.Read), tok(total.Sent), tok(held)
	return s
}

// pairedDevices lists every device paired with any app, newest first.
func pairedDevices() []pairedDevice {
	out := []pairedDevice{}
	for _, s := range savedShares() {
		for _, d := range s.Devices {
			name := d.Name
			if d.Relay {
				name = "localplace relay"
			}
			out = append(out, pairedDevice{App: s.Target, Port: s.Port, ID: d.ID, Name: name, IP: d.IP,
				LastSeen: d.LastSeen.Format("Jan 2 15:04"), seen: d.LastSeen})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seen.After(out[j].seen) })
	return out
}
