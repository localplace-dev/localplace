package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// While macOS is asking about a folder, nothing reads in it and nobody
// waits; once it answers, everything is there.
func TestFolderGate(t *testing.T) {
	guard, probe := guardedFolder, probeFolder
	asked := t.TempDir()
	answer := make(chan error, 1)
	var probes atomic.Int32
	guardedFolder = func(dir string) string {
		if len(dir) >= len(asked) && dir[:len(asked)] == asked {
			return asked
		}
		return ""
	}
	probeFolder = func(string) error { probes.Add(1); return <-answer }
	folderAsks = map[string]*folderAsk{}
	gateFolders.Store(true)
	t.Cleanup(func() {
		gateFolders.Store(false)
		guardedFolder, probeFolder = guard, probe
		folderAsks = map[string]*folderAsk{}
	})
	dir := filepath.Join(asked, "app", "web")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(asked, "app", "package.json"), []byte("{}"), 0o644)

	start := time.Now()
	if folderReady(dir) || projectOf(dir) != dir || rootOf(dir) != dir {
		t.Fatal("read a folder macOS is still asking about")
	}
	if b, _ := gitBrief(dir); b != "" || time.Since(start) > 3*folderWait {
		t.Fatal("waited for the answer")
	}
	if w, _ := folderNews(); len(w) != 1 || probes.Load() != 1 {
		t.Fatalf("waiting %v, asked %d times", w, probes.Load())
	}
	if !folderReady(t.TempDir()) {
		t.Fatal("other folders wait too")
	}
	answer <- nil
	for i := 0; !folderReady(dir); i++ {
		if i > 100 {
			t.Fatal("never noticed the yes")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if projectOf(dir) != filepath.Join(asked, "app") {
		t.Fatal(projectOf(dir))
	}

	// A no: reads fail at once, and the page can say so.
	folderAsks = map[string]*folderAsk{}
	answer <- &fs.PathError{Op: "open", Path: asked, Err: fs.ErrPermission}
	if !folderReady(dir) {
		t.Fatal("a no should not wait")
	}
	if _, d := folderNews(); len(d) != 1 {
		t.Fatal(d)
	}
}
