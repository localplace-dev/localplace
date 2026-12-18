//go:build !(darwin && cgo)

package main

// No native window here yet: the command center opens in the browser.
func showCenterWindow(string) bool { return false }
