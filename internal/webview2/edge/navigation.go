//go:build windows

package edge

// Added for privvy: navigation calls the upstream package doesn't expose.

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// WebView returns the underlying ICoreWebView2, or nil before it is ready.
func (e *Chromium) WebView() *ICoreWebView2 { return e.webview }

func (i *ICoreWebView2) call0(p ComProc) error {
	_, _, err := p.Call(uintptr(unsafe.Pointer(i)))
	if err != windows.ERROR_SUCCESS {
		return err
	}
	return nil
}

func (i *ICoreWebView2) GoBack() error    { return i.call0(i.vtbl.GoBack) }
func (i *ICoreWebView2) GoForward() error { return i.call0(i.vtbl.GoForward) }
func (i *ICoreWebView2) Reload() error    { return i.call0(i.vtbl.Reload) }
func (i *ICoreWebView2) Stop() error      { return i.call0(i.vtbl.Stop) }

func (i *ICoreWebView2) getString(p ComProc) (string, error) {
	var s *uint16
	_, _, err := p.Call(uintptr(unsafe.Pointer(i)), uintptr(unsafe.Pointer(&s)))
	if err != windows.ERROR_SUCCESS {
		return "", err
	}
	out := windows.UTF16PtrToString(s)
	windows.CoTaskMemFree(unsafe.Pointer(s))
	return out, nil
}

func (i *ICoreWebView2) GetSource() (string, error)        { return i.getString(i.vtbl.GetSource) }
func (i *ICoreWebView2) GetDocumentTitle() (string, error) { return i.getString(i.vtbl.GetDocumentTitle) }

func (i *ICoreWebView2) getBool(p ComProc) bool {
	var b int32
	_, _, _ = p.Call(uintptr(unsafe.Pointer(i)), uintptr(unsafe.Pointer(&b)))
	return b != 0
}

func (i *ICoreWebView2) GetCanGoBack() bool    { return i.getBool(i.vtbl.GetCanGoBack) }
func (i *ICoreWebView2) GetCanGoForward() bool { return i.getBool(i.vtbl.GetCanGoForward) }
