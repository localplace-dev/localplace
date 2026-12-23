package main

// macOS asks before an app may read Desktop, Documents or Downloads, and
// whatever reads there waits until someone answers. Projects often live in
// those folders, so the command center checks here first: the page always
// loads, shows what it can, and says what macOS is asking. Everything else
// (agents, the command line) reads as usual.

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	folderWait  = 400 * time.Millisecond // an answer that was already given comes back in well under this
	folderAgain = 10 * time.Second       // look again after a no: it can be changed in System Settings
)

type folderAsk struct {
	done   chan struct{}
	denied bool // read after done is closed
	at     time.Time
}

var (
	gateFolders atomic.Bool // only the command center sets it
	folderMu    sync.Mutex
	folderAsks  = map[string]*folderAsk{}

	guardedFolder = func(dir string) string {
		if runtime.GOOS != "darwin" {
			return ""
		}
		return homeFolder(dir)
	}
	probeFolder = func(p string) error {
		_, err := os.ReadDir(p)
		return err
	}
)

// homeFolder is the Desktop, Documents or Downloads folder dir is in, or "".
func homeFolder(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, n := range []string{"Desktop", "Documents", "Downloads"} {
		p := filepath.Join(home, n)
		if d := filepath.Clean(dir); d == p || strings.HasPrefix(d, p+string(filepath.Separator)) {
			return p
		}
	}
	return ""
}

// folderReady reports whether reading in dir returns right away. False means
// macOS is still asking; after a no, reads fail at once, which is fine.
func folderReady(dir string) bool {
	if !gateFolders.Load() {
		return true
	}
	p := guardedFolder(dir)
	if p == "" {
		return true
	}
	folderMu.Lock()
	f := folderAsks[p]
	first := f == nil
	if !first {
		select {
		case <-f.done:
			first = f.denied && time.Since(f.at) > folderAgain
		default:
		}
	}
	if first {
		f = &folderAsk{done: make(chan struct{}), at: time.Now()}
		folderAsks[p] = f
		go func() {
			f.denied = os.IsPermission(probeFolder(p))
			close(f.done)
		}()
	}
	folderMu.Unlock()
	if first {
		select {
		case <-f.done:
		case <-time.After(folderWait):
		}
	}
	select {
	case <-f.done:
		return true
	default:
		return false
	}
}

// folderNews is the folders macOS is asking about, and the ones it was told
// localplace can't read.
func folderNews() (waiting, denied []string) {
	waiting, denied = []string{}, []string{}
	folderMu.Lock()
	defer folderMu.Unlock()
	for p, f := range folderAsks {
		select {
		case <-f.done:
			if f.denied {
				denied = append(denied, filepath.Base(p))
			}
		default:
			waiting = append(waiting, filepath.Base(p))
		}
	}
	sort.Strings(waiting)
	sort.Strings(denied)
	return
}
