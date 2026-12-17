package main

// Live files: a running agent session or Circuit leaves a small "I'm running"
// file in the config folder (0600, refreshed every few seconds, removed when
// it stops). The dashboard reads them to show what's going on. They never
// leave this computer.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	liveEvery = 3 * time.Second
	liveFresh = 12 * time.Second // older than this: the process is gone
)

func liveDir() string { return filepath.Join(configDir(), "live") }

// startLive keeps kind-<pid>.json up to date with get() until stop is called.
func startLive(kind string, get func() any) (stop func()) {
	path := filepath.Join(liveDir(), fmt.Sprintf("%s-%d.json", kind, os.Getpid()))
	write := func() {
		b, err := json.Marshal(get())
		if err != nil {
			return
		}
		os.MkdirAll(liveDir(), 0o700)
		tmp := path + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			os.Rename(tmp, path)
		}
	}
	write()
	done := make(chan struct{})
	t := time.NewTicker(liveEvery)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-t.C:
				write()
			}
		}
	}()
	var stopped bool
	return func() {
		if stopped {
			return
		}
		stopped = true
		t.Stop()
		close(done)
		os.Remove(path)
	}
}

// readLive returns the fresh files of one kind, and clears out stale ones.
func readLive(kind string) []json.RawMessage {
	files, _ := filepath.Glob(filepath.Join(liveDir(), kind+"-*.json"))
	var out []json.RawMessage
	for _, f := range files {
		if strings.HasSuffix(f, ".tmp") {
			continue
		}
		fi, err := os.Stat(f)
		if err != nil {
			continue
		}
		if age := time.Since(fi.ModTime()); age > liveFresh {
			if age > time.Minute {
				os.Remove(f)
			}
			continue
		}
		if b, err := os.ReadFile(f); err == nil && json.Valid(b) {
			out = append(out, b)
		}
	}
	return out
}
