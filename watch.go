package main

// lane_watch: re-run a command whenever a lane's files change, and tell the
// agent (on its next reply) when the result flips: passing to failing, or
// failing to passing. Every run lands in the lane's test record like
// lane_run. MCP gives a server no way to speak first, so events ride along.

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

const (
	watchEvery    = time.Second
	watchSettle   = 800 * time.Millisecond // wait for a burst of saves to finish
	watchMaxFiles = 20000
)

// tellEvent queues something that happened in a lane, for the agent.
func (b *lab) tellEvent(msg string) {
	b.mu.Lock()
	b.events = append(b.events, msg)
	b.mu.Unlock()
}

func (b *lab) takeEvents() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.events
	b.events = nil
	return m
}

// fingerprint sums the lane's file sizes and times (skipping .git,
// node_modules and dot folders), so any save changes it.
func fingerprint(dir string) (int64, int) {
	var sum int64
	n := 0
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "dist" || name == "build") {
				return filepath.SkipDir
			}
			return nil
		}
		if n++; n > watchMaxFiles {
			return filepath.SkipAll
		}
		if info, err := d.Info(); err == nil {
			sum += info.ModTime().UnixNano() ^ info.Size()<<1
		}
		return nil
	})
	return sum, n
}

func (s *mcpServer) toolLaneWatch(args json.RawMessage) (string, error) {
	a, err := parse[struct {
		Name, Command string
		Stop          bool
	}](args)
	if err != nil {
		return "", err
	}
	l, err := s.laneOrErr(a.Name)
	if err != nil {
		return "", err
	}
	l.mu.Lock()
	if l.watchStop != nil {
		l.watchStop()
		l.watchStop = nil
	}
	l.mu.Unlock()
	if a.Stop {
		return "Stopped watching lane " + a.Name + ".", nil
	}
	if strings.TrimSpace(a.Command) == "" {
		return "", fmt.Errorf("command is required: what to run on every change, e.g. \"npm test\"")
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.mu.Lock()
	l.watchStop = cancel
	l.mu.Unlock()
	go s.watch(ctx, l, a.Command)
	return fmt.Sprintf("Watching lane %s: `%s` runs after every change to its files. You'll hear here when it starts failing or passes again; every run is in lane_report.", a.Name, a.Command), nil
}

func (s *mcpServer) watch(ctx context.Context, l *lane, command string) {
	last, _ := fingerprint(l.workdir)
	state := "" // "pass" or "fail" after the first run
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.exited:
			return
		case <-t.C:
		}
		fp, _ := fingerprint(l.workdir)
		if fp == last {
			continue
		}
		// Let a burst of saves settle, then run once.
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(watchSettle):
			}
			next, _ := fingerprint(l.workdir)
			if next == fp {
				break
			}
			fp = next
		}
		last = fp
		r := l.runIn(command, 0)
		now := "pass"
		if r.ExitCode != 0 || r.TimedOut {
			now = "fail"
		}
		switch {
		case now == "fail" && state != "fail":
			line := strings.TrimSpace(tailLines(r.Output, 1))
			s.lab.tellEvent(fmt.Sprintf("lane %s: `%s` started FAILING after the latest change (exit %d): %s", l.Name, command, r.ExitCode, clip(line, 160)))
		case now == "pass" && state == "fail":
			s.lab.tellEvent(fmt.Sprintf("lane %s: `%s` passes again", l.Name, command))
		}
		state = now
	}
}
