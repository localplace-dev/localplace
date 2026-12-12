//go:build darwin && !cgo

package main

import "fmt"

// Built without cgo for macOS (cross-compiled), there is no menu bar icon:
// the command center opens in the browser and runs until Quit there.
func runTray(c *center) {
	fmt.Println("Press Ctrl+C or use Quit in the command center to stop.")
	<-c.quit
}
