//go:build !(darwin && !cgo)

package main

import (
	_ "embed"
	"fmt"
	"runtime"
	"time"

	"fyne.io/systray"
)

// The menu bar (macOS) or system tray (Windows, Linux) icon. Clicking it
// opens the command center; the menu shows what's being shared.

//go:embed trayicon/tray-template.png
var trayTemplatePNG []byte

//go:embed trayicon/tray-color.png
var trayColorPNG []byte

func runTray(c *center) {
	systray.Run(func() { trayReady(c) }, func() {})
}

func trayReady(c *center) {
	switch runtime.GOOS {
	case "darwin":
		systray.SetTemplateIcon(trayTemplatePNG, trayColorPNG)
	case "windows":
		systray.SetIcon(pngToICO(trayColorPNG))
	default:
		systray.SetIcon(trayColorPNG)
	}
	systray.SetTooltip("localplace")
	systray.SetOnTapped(func() { openURL(c.url()) }) // left click on Windows and Linux

	open := systray.AddMenuItem("Open command center", "Show your apps, QR codes and paired phones")
	status := systray.AddMenuItem("Not sharing anything", "")
	status.Disable()
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit localplace", "Stop all sharing and quit")

	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		last := -1
		for {
			select {
			case <-open.ClickedCh:
				openURL(c.url())
			case <-quit.ClickedCh:
				c.shutdown()
			case <-c.quit:
				systray.Quit()
				return
			case <-t.C:
				if n := c.running(); n != last {
					last = n
					switch n {
					case 0:
						status.SetTitle("Not sharing anything")
					case 1:
						status.SetTitle("Sharing 1 app on your Wi-Fi")
					default:
						status.SetTitle(fmt.Sprintf("Sharing %d apps on your Wi-Fi", n))
					}
				}
			}
		}
	}()
}

// pngToICO wraps a PNG in an .ico container, which Windows accepts since Vista.
func pngToICO(png []byte) []byte {
	n := len(png)
	h := []byte{
		0, 0, 1, 0, 1, 0, // ICONDIR: reserved, type 1 (icon), 1 image
		64, 64, 0, 0, 1, 0, 32, 0, // 64x64 (our PNG), no palette, reserved, 1 plane, 32 bpp
		byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24), // image size
		22, 0, 0, 0, // offset of the image data
	}
	return append(h, png...)
}
