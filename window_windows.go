//go:build windows

package main

// The command center in its own localplace window (Windows), instead of a
// browser tab: a plain Win32 window with Microsoft's Edge engine (WebView2,
// part of Windows 10 and 11) showing the local page. If WebView2 can't start,
// showCenterWindow says so and the page opens in the browser as before.
//
// The window lives on its own locked OS thread with its own message loop (the
// tray icon has the main one). Closing it only hides it, like on macOS: the
// @ stays in the tray, and opening it again brings the same window back.

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"localplace.dev/internal/webview2/edge"
	"localplace.dev/internal/webview2/w32"
)

var (
	wUser32   = windows.NewLazySystemDLL("user32.dll")
	wGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	wKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	wDwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	wRegisterClassExW         = wUser32.NewProc("RegisterClassExW")
	wCreateWindowExW          = wUser32.NewProc("CreateWindowExW")
	wDefWindowProcW           = wUser32.NewProc("DefWindowProcW")
	wGetMessageW              = wUser32.NewProc("GetMessageW")
	wTranslateMessage         = wUser32.NewProc("TranslateMessage")
	wDispatchMessageW         = wUser32.NewProc("DispatchMessageW")
	wPostMessageW             = wUser32.NewProc("PostMessageW")
	wShowWindow               = wUser32.NewProc("ShowWindow")
	wIsIconic                 = wUser32.NewProc("IsIconic")
	wSetForegroundWindow      = wUser32.NewProc("SetForegroundWindow")
	wAllowSetForegroundWindow = wUser32.NewProc("AllowSetForegroundWindow")
	wSendMessageW             = wUser32.NewProc("SendMessageW")
	wLoadCursorW              = wUser32.NewProc("LoadCursorW")
	wCreateIconFromResourceEx = wUser32.NewProc("CreateIconFromResourceEx")
	wGetDpiForWindow          = wUser32.NewProc("GetDpiForWindow")
	wSetWindowPos             = wUser32.NewProc("SetWindowPos")
	wSetProcessDpiAwareness   = wUser32.NewProc("SetProcessDpiAwarenessContext")
	wCreateSolidBrush         = wGdi32.NewProc("CreateSolidBrush")
	wGetModuleHandleW         = wKernel32.NewProc("GetModuleHandleW")
	wDwmSetWindowAttribute    = wDwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	cwWsOverlappedWindow = 0x00CF0000
	cwWsClipChildren     = 0x02000000
	cwUseDefault         = 0x80000000
	cwSwHide             = 0
	cwSwShowNormal       = 1
	cwSwRestore          = 9
	cwWmSize             = 0x0005
	cwWmMove             = 0x0003
	cwWmClose            = 0x0010
	cwWmSetIcon          = 0x0080
	cwWmShow             = 0x0400 + 1 // WM_USER+1: show the window (another thread asked)
)

type cwWndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

// The one window, shared between the window thread and everyone else.
var centerWin struct {
	mu       sync.Mutex
	hwnd     uintptr
	web      *edge.Chromium
	starting bool
	failed   bool
	home     string // scheme://host:port the window shows
	pending  string // the address to show next (set by showCenterWindow)
}

// Sharp text on scaled screens: set for the whole process before any window
// (the tray's included) exists. Windows 10 1703 and later.
func init() {
	if wSetProcessDpiAwareness.Find() == nil {
		wSetProcessDpiAwareness.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
}

func showCenterWindow(u string) bool {
	if os.Getenv("LOCALPLACE_NO_WINDOW") != "" {
		return false
	}
	w := &centerWin
	w.mu.Lock()
	switch {
	case w.failed:
		w.mu.Unlock()
		return false
	case w.hwnd != 0:
		w.pending = u
		hwnd := w.hwnd
		w.mu.Unlock()
		wPostMessageW.Call(hwnd, cwWmShow, 0, 0)
		return true
	case w.starting:
		w.pending = u
		w.mu.Unlock()
		return true
	}
	w.starting = true
	w.pending = u
	w.mu.Unlock()

	ok := make(chan bool, 1)
	go centerWindowThread(ok)
	if <-ok {
		return true
	}
	w.mu.Lock()
	w.failed, w.starting = true, false
	w.mu.Unlock()
	return false
}

// allowForeground lets the running localplace bring its window to the front
// when this (second) launch asks it to; Windows otherwise only flashes it.
func allowForeground() { wAllowSetForegroundWindow.Call(^uintptr(0)) } // ASFW_ANY

func centerWindowThread(ok chan<- bool) {
	runtime.LockOSThread()             // a window and its web view belong to one thread
	w32.Ole32CoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED

	inst, _, _ := wGetModuleHandleW.Call(0)
	cursor, _, _ := wLoadCursorW.Call(0, 32512) // IDC_ARROW
	icon, _, _ := wCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&trayColorPNG[0])), uintptr(len(trayColorPNG)), 1, 0x00030000, 0, 0, 0)
	sky, _, _ := wCreateSolidBrush.Call(0x200B07) // RGB(7,11,32): the space sky, so there's no white flash
	cls := cwWndClassEx{
		wndProc:    syscall.NewCallback(centerWndProc),
		instance:   inst,
		icon:       icon,
		iconSm:     icon,
		cursor:     cursor,
		background: sky,
		className:  windows.StringToUTF16Ptr("LocalplaceCenter"),
	}
	cls.size = uint32(unsafe.Sizeof(cls))
	wRegisterClassExW.Call(uintptr(unsafe.Pointer(&cls)))
	hwnd, _, _ := wCreateWindowExW.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("LocalplaceCenter"))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("localplace"))), cwWsOverlappedWindow|cwWsClipChildren,
		cwUseDefault, cwUseDefault, 1200, 840, 0, 0, inst, 0)
	if hwnd == 0 {
		ok <- false
		return
	}
	wSendMessageW.Call(hwnd, cwWmSetIcon, 1, icon)
	wSendMessageW.Call(hwnd, cwWmSetIcon, 0, icon)
	dark := int32(1) // dark title bar (Windows 10 20H1+ and 11; ignored elsewhere)
	wDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
	if dpi, _, _ := wGetDpiForWindow.Call(hwnd); dpi > 96 { // size for the screen's scaling
		wSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(1200*dpi/96), uintptr(840*dpi/96), 0x0002|0x0004|0x0010) // NOMOVE|NOZORDER|NOACTIVATE
	}

	wShowWindow.Call(hwnd, cwSwShowNormal)
	wShowWindow.Call(hwnd, cwSwShowNormal)

	web := edge.NewChromium()
	web.DataPath = filepath.Join(configDir(), "window")
	web.MessageCallback = centerWindowMessage
	web.NavigationCompletedCallback = func(wv *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		src, _ := wv.GetSource()
		title, _ := wv.GetDocumentTitle()
		windowLog("loaded " + src + " title=" + title)
	}
	if !web.Embed(hwnd) {
		ok <- false
		return
	}
	if c := web.GetController(); c != nil {
		if c2 := c.GetICoreWebView2Controller2(); c2 != nil {
			_ = c2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 255, R: 7, G: 11, B: 32})
		}
	}
	if s, err := web.GetSettings(); err == nil {
		_ = s.PutIsStatusBarEnabled(false)
	}
	web.Init(centerLinkScript)
	web.Resize()

	centerWin.mu.Lock()
	centerWin.hwnd, centerWin.web, centerWin.starting = hwnd, web, false
	centerWin.mu.Unlock()
	centerWindowShow(hwnd)
	ok <- true

	var m w32.Msg
	for {
		r, _, _ := wGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		wTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		wDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// centerWindowShow loads the page if it's new (or asks for a part of it,
// like #signin) and brings the window to the front. Window thread only.
func centerWindowShow(hwnd uintptr) {
	w := &centerWin
	w.mu.Lock()
	u, web := w.pending, w.web
	w.pending = ""
	load := false
	if p, err := url.Parse(u); err == nil && u != "" {
		home := p.Scheme + "://" + p.Host
		load = home != w.home || p.Fragment != ""
		w.home = home
	}
	w.mu.Unlock()
	if load && web != nil {
		windowLog("navigate " + u)
		web.Navigate(u)
	}
	if iconic, _, _ := wIsIconic.Call(hwnd); iconic != 0 {
		wShowWindow.Call(hwnd, cwSwRestore)
	} else {
		// Twice: Windows may swap the first call for how this process was
		// started (a hidden console), the second one always shows it.
		wShowWindow.Call(hwnd, cwSwShowNormal)
		wShowWindow.Call(hwnd, cwSwShowNormal)
	}
	wSetForegroundWindow.Call(hwnd)
	if web != nil {
		web.Focus()
	}
}

func centerWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	web := centerWin.web
	switch msg {
	case cwWmSize:
		if web != nil {
			web.Resize()
		}
	case cwWmMove:
		if web != nil {
			_ = web.NotifyParentWindowPositionChanged()
		}
	case cwWmClose: // hide, don't quit: the @ in the tray keeps everything running
		wShowWindow.Call(hwnd, cwSwHide)
		return 0
	case cwWmShow:
		centerWindowShow(hwnd)
		return 0
	}
	r, _, _ := wDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// Links that leave this computer open in the default browser, as on macOS.
// The page asks through window.chrome.webview.postMessage("open <url>").
const centerLinkScript = `(function(){
  var ext = function(u){ try { var x = new URL(u, location.href);
    return (x.origin !== location.origin && /^https?:$/.test(x.protocol)) ? x.href : null } catch(e) { return null } };
  document.addEventListener('click', function(e){
    var a = e.target && e.target.closest && e.target.closest('a[href]'); if (!a) return;
    var u = ext(a.href) || (a.target === '_blank' ? a.href : null); if (!u) return;
    e.preventDefault(); window.chrome.webview.postMessage('open ' + u);
  }, true);
  document.addEventListener('DOMContentLoaded', function(){ window.chrome.webview.postMessage('page ' + document.body.innerText.length + ' chars') });
  var o = window.open;
  window.open = function(u){ var x = u && ext(u); if (x) { window.chrome.webview.postMessage('open ' + x); return null } return o.apply(window, arguments) };
})();`

// windowLog notes what the window did, when LOCALPLACE_WINDOW_LOG names a file.
func windowLog(line string) {
	if p := os.Getenv("LOCALPLACE_WINDOW_LOG"); p != "" {
		if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			f.WriteString(line + "\n")
			f.Close()
		}
	}
}

func centerWindowMessage(m string) {
	windowLog("message " + m)
	u, ok := strings.CutPrefix(m, "open ")
	if !ok {
		return
	}
	if p, err := url.Parse(u); err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" {
		openURL(p.String())
	}
}
