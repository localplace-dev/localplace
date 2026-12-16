package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// privvy (localplace.dev/privvy) is our private browser: every window starts
// with no cookies, logins, cache or extensions and keeps nothing when it
// closes. Opening your app there shows it exactly like a first-time visitor
// sees it, while your phone shows it through localplace.

// privvyPath finds an installed privvy, or returns "".
func privvyPath() string {
	if p, err := exec.LookPath("privvy"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{"/Applications/privvy.app/Contents/MacOS/privvy",
			filepath.Join(home, "Applications/privvy.app/Contents/MacOS/privvy"),
			filepath.Join(home, ".local/bin/privvy")}
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			cands = []string{filepath.Join(d, "Programs", "privvy", "privvy.exe")}
		}
	default:
		cands = []string{filepath.Join(home, ".local/bin/privvy"), "/usr/local/bin/privvy"}
	}
	for _, c := range cands {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

const privvyMissing = "privvy isn't installed. Get it free at https://localplace.dev/privvy/ (one line: curl -fsSL https://localplace.dev/privvy/install.sh | sh)"

// openInPrivvy opens u in a new clean privvy window.
func openInPrivvy(u string) error {
	p := privvyPath()
	if p == "" {
		return fmt.Errorf("%s", privvyMissing)
	}
	cmd := exec.Command(p, u)
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start privvy: %w", err)
	}
	go cmd.Wait() // privvy runs on its own; reap it when it exits
	return nil
}

// cleanURL is the address privvy opens for a share: the app itself when it's
// on this computer, otherwise localplace's own link on this computer.
func (s *share) cleanURL() string {
	t := s.a.target
	if t.local() && t.key == "" {
		return fmt.Sprintf("%s://localhost:%d/", t.scheme, t.port)
	}
	return s.a.link("127.0.0.1")
}
