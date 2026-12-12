package main

import (
	"syscall"
	"unsafe"
)

// When localplace.exe is double-clicked, Windows gives it its own console
// window. The command center doesn't need one, so close it. Started from a
// terminal (which shares its console), nothing changes.
func init() {
	k := syscall.NewLazyDLL("kernel32.dll")
	var pids [2]uint32
	n, _, _ := k.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), 2)
	if n == 1 {
		k.NewProc("FreeConsole").Call()
	}
}
