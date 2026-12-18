package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// privvy (localplace.dev/privvy) is our private browser: every window starts
// with no cookies, logins, cache or extensions and keeps nothing when it
// closes. Opening your app there shows it exactly like a first-time visitor
// sees it, while your phone shows it through localplace.

// privvyPath finds an installed privvy, or returns "".
func privvyPath() string {
	if p := os.Getenv("LOCALPLACE_PRIVVY"); p != "" { // a specific privvy, e.g. a dev build
		return p
	}
	// The privvy inside the localplace app (one download has both).
	if self, err := os.Executable(); err == nil && runtime.GOOS == "darwin" {
		p := filepath.Join(filepath.Dir(self), "..", "Resources", "privvy.app", "Contents", "MacOS", "privvy")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return filepath.Clean(p)
		}
	}
	// Windows installs them side by side: localplace.exe and privvy.exe.
	if self, err := os.Executable(); err == nil && runtime.GOOS == "windows" {
		p := filepath.Join(filepath.Dir(self), "privvy.exe")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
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
			cands = []string{filepath.Join(d, "Programs", "localplace", "privvy.exe"), filepath.Join(d, "Programs", "privvy", "privvy.exe")}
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

// openInPrivvyTabs opens several pages as tabs in one clean privvy window
// (privvy 0.1.12+ on macOS, 0.1.13+ on Windows), or a window each with an
// older privvy.
func openInPrivvyTabs(urls []string) error {
	p := privvyPath()
	if p == "" {
		return fmt.Errorf("%s", privvyMissing)
	}
	min := [3]int{0, 1, 12} // tabs on macOS
	if runtime.GOOS == "windows" {
		min = [3]int{0, 1, 13} // and on Windows
	}
	if len(urls) < 2 || !privvyAtLeast(p, min) {
		for _, u := range urls {
			if err := openInPrivvy(u); err != nil {
				return err
			}
		}
		return nil
	}
	cmd := exec.Command(p, append([]string{"--tabs"}, urls...)...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start privvy: %w", err)
	}
	go cmd.Wait()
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

// privvyAtLeast reports whether the privvy at path is version want or newer
// (dev builds count as new).
func privvyAtLeast(path string, want [3]int) bool {
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		return false
	}
	v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "privvy"))
	if v == "dev" {
		return true
	}
	var got [3]int
	if _, err := fmt.Sscanf(strings.TrimPrefix(v, "v"), "%d.%d.%d", &got[0], &got[1], &got[2]); err != nil {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return got[i] > want[i]
		}
	}
	return true
}
