package main

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

// printQR draws a QR code with half-block characters, two rows per line.
// Light modules are drawn as filled blocks, which suits the dark background
// most terminals use.
func printQR(text string) { fmt.Print(qrText(text)) }

// qrText is the QR code as text (half blocks, two rows per line).
func qrText(text string) string {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	const quiet = 2
	n := code.Size
	light := func(x, y int) bool {
		if x < 0 || y < 0 || x >= n || y >= n {
			return true // quiet zone
		}
		return !code.Black(x, y)
	}
	var b strings.Builder
	for y := -quiet; y < n+quiet; y += 2 {
		b.WriteString("  ")
		for x := -quiet; x < n+quiet; x++ {
			top, bottom := light(x, y), light(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}
