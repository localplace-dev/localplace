package main

// The look of localplace's own pages (the app, the version sidebar) and of
// privvy: "space" (the default, a night sky), "classic" (plain desktop gray)
// or "classic-dark". One setting for all of them, in a file privvy reads too.

import (
	"os"
	"path/filepath"
	"strings"
)

func uiThemePath() string { return filepath.Join(configDir(), "theme") }

func uiTheme() string {
	b, _ := os.ReadFile(uiThemePath())
	switch t := strings.TrimSpace(string(b)); t {
	case "classic", "classic-dark":
		return t
	}
	return "space"
}

func setUITheme(t string) error {
	if t != "classic" && t != "classic-dark" {
		t = "space"
	}
	os.MkdirAll(configDir(), 0o700)
	return os.WriteFile(uiThemePath(), []byte(t+"\n"), 0o600)
}

// themedHTML puts the theme on a page's <html> before it's sent, so the page
// never flashes the other look.
func themedHTML(page string) string {
	t := uiTheme()
	if t == "space" {
		return page
	}
	if i := strings.Index(page, "<html"); i >= 0 {
		return page[:i+5] + ` data-theme="` + t + `"` + page[i+5:]
	}
	return page
}
