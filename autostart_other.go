//go:build !darwin && !windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Start at login on Linux and other desktops: an XDG autostart entry.

func autostartPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "autostart", "localplace.desktop")
}

func loginSupported() bool { return true }

func startAtLogin() bool {
	_, err := os.Stat(autostartPath())
	return err == nil
}

func setStartAtLogin(on bool) error {
	p := autostartPath()
	if !on {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	entry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=localplace\nExec=\"%s\" app --background\nX-GNOME-Autostart-enabled=true\n", exe)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(entry), 0o644)
}
