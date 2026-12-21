//go:build !(darwin && !cgo)

package main

import (
	_ "embed"
	"fmt"
	"runtime"
	"sync"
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
	systray.SetOnTapped(func() { c.open() }) // left click on Windows and Linux

	open := systray.AddMenuItem("Open localplace", "Show your apps, QR codes, versions and paired phones")
	systray.AddSeparator()
	phoneHead := systray.AddMenuItem("Your phone", "")
	phoneHead.Disable()
	// One switch per app you've shown on a phone. Menu items can't be
	// removed, so there's a fixed set, shown or hidden as apps come and go.
	var mu sync.Mutex
	slots := make([]*systray.MenuItem, 8)
	ports := make([]int, len(slots))
	refresh := make(chan struct{}, 1)
	for i := range slots {
		slots[i] = systray.AddMenuItemCheckbox("", "Turn this app on or off for your phone", false)
		slots[i].Hide()
		go func(i int) {
			for range slots[i].ClickedCh {
				mu.Lock()
				port, on := ports[i], slots[i].Checked()
				mu.Unlock()
				if port == 0 {
					continue
				}
				if err := c.switchPhone(port, !on); err != nil {
					warn("%v", err)
					c.open() // the error and the QR code are there
				} else if !on && pairedTo(c, port) == 0 {
					c.open() // nothing paired yet: show the QR code to scan
				}
				select {
				case refresh <- struct{}{}:
				default:
				}
			}
		}(i)
	}
	none := systray.AddMenuItem("Show an app on your phone…", "Pick an app and scan its QR code")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit localplace", "Stop sharing for now and quit. Apps you left on come back on when localplace starts again.")

	update := func() {
		apps := c.phoneApps()
		mu.Lock()
		defer mu.Unlock()
		for i, it := range slots {
			if i >= len(apps) {
				ports[i] = 0
				it.Hide()
				continue
			}
			a := apps[i]
			ports[i] = a.Port
			title := a.Target
			switch {
			case a.On && !a.AppUp:
				title += "  ·  on (app not running yet)"
			case a.On:
				title += "  ·  on your phone"
			case !a.AppUp:
				title += "  ·  off (app not running)"
			default:
				title += "  ·  off"
			}
			it.SetTitle(title)
			if a.On {
				it.Check()
			} else {
				it.Uncheck()
			}
			it.Show()
		}
		on := 0
		for _, a := range apps {
			if a.On {
				on++
			}
		}
		switch {
		case len(apps) == 0:
			phoneHead.SetTitle("Your phone: nothing shown yet")
		case on == 0:
			phoneHead.SetTitle("Your phone: off")
		case on == 1:
			phoneHead.SetTitle("Your phone: 1 app on")
		default:
			phoneHead.SetTitle(fmt.Sprintf("Your phone: %d apps on", on))
		}
	}

	go func() {
		update()
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-open.ClickedCh:
				c.open()
			case <-none.ClickedCh:
				c.open()
			case <-quit.ClickedCh:
				c.shutdown()
			case <-c.quit:
				systray.Quit()
				return
			case <-refresh:
				update()
			case <-t.C:
				update()
			}
		}
	}()
}

// pairedTo counts the phones paired to a running share.
func pairedTo(c *center, port int) int {
	c.mu.Lock()
	s := c.shares[port]
	c.mu.Unlock()
	if s == nil || s.a.state == nil {
		return 0
	}
	return s.a.state.deviceCount()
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
