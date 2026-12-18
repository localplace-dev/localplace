//go:build darwin && cgo

package main

// The command center in its own localplace window (macOS), instead of a
// browser tab: a native window with a web view of the local page.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
void lpShowWindow(const char *url);
*/
import "C"
import "unsafe"

func showCenterWindow(u string) bool {
	cu := C.CString(u)
	defer C.free(unsafe.Pointer(cu))
	C.lpShowWindow(cu)
	return true
}

// allowForeground: macOS activates the running app itself.
func allowForeground() {}
