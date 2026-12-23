//go:build !windows

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func waitStatus(t *testing.T, id, want string) *appInfo {
	t.Helper()
	var a *appInfo
	for i := 0; i < 100; i++ {
		dropAppCache()
		if a = findApp(id); a != nil && a.Status == want {
			return a
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("app never became %q: %+v\n%s", want, a, appLogText(id, 20))
	return nil
}

// An app you set up: starts on its port, is kept running when it dies,
// stops for good when you stop it, and a taken port is named.
func TestAppLifecycle(t *testing.T) {
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	t.Setenv("CLAUDE_TEST_LEAK", "1")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("hi"), 0o644)
	port := freePort(t)
	if err := runApp(appID(dir, port), false); err == nil {
		t.Fatal("started an app nobody set up")
	}
	id, err := saveApp("", dir, "echo leak=[$CLAUDE_TEST_LEAK] port=$PORT; python3 -m http.server {port} --bind 127.0.0.1; true", port)
	if err != nil {
		t.Fatal(err)
	}
	if err := runApp(id, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopApp(id) })
	a := waitStatus(t, id, "up")
	if !a.Ours || a.Open {
		t.Fatalf("%+v", a)
	}
	if l := appLogText(id, 50); !strings.Contains(l, fmt.Sprintf("leak=[] port=%d", port)) {
		t.Fatalf("environment: %s", l)
	}

	// A second app on the same port is refused, saying who has it.
	other, _ := saveApp("", t.TempDir(), "sleep 60", port)
	if err := runApp(other, false); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("taken port: %v", err)
	}
	forgetApp(other)

	// It dies by itself: crashed; with keep on, it comes back.
	recs, _ := readApps()
	first := recs[id].PID
	killGroup(first)
	waitStatus(t, id, "crashed")
	for i := 0; ; i++ { // the reason is written just after it ends
		if recs, _ := readApps(); recs[id].Exit != "" {
			break
		}
		if i > 50 {
			t.Fatal("no reason")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := keepApp(id, true); err != nil {
		t.Fatal(err)
	}
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() { watchApps(quit); close(done) }()
	t.Cleanup(func() { close(quit); <-done })
	waitStatus(t, id, "up")
	recs, _ = readApps()
	if recs[id].PID == first {
		t.Fatal("not a new process")
	}

	// You stop it: off, and it stays off.
	if err := stopApp(id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	waitStatus(t, id, "off")
	if portBusy(port) {
		t.Fatal("still answering")
	}
}

// A pid that now belongs to another program must never be taken for the app.
func TestAppReusedPID(t *testing.T) {
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	r := &appRec{PID: os.Getpid(), PIDStart: "Mon Jan 1 00:00:00 2001"}
	if r.alive() {
		t.Fatal("another program's pid counted as the app")
	}
	r.PIDStart = procStart(os.Getpid())
	if !r.alive() {
		t.Fatal("start time not read")
	}
}

func TestKeeperBackoff(t *testing.T) {
	k := &appKeeper{tries: map[string][]time.Time{}}
	if !k.due("a") {
		t.Fatal("first restart waits")
	}
	k.tries["a"] = []time.Time{time.Now()}
	if k.due("a") {
		t.Fatal("restarts without a pause")
	}
	for len(k.tries["a"]) < keepTries {
		k.tries["a"] = append(k.tries["a"], time.Now().Add(-5*time.Minute))
	}
	if k.due("a") || !k.gaveUp("a") {
		t.Fatal("never gives up")
	}
}

func TestAppParsing(t *testing.T) {
	if l := lastLines("── Dec 23\nconnecting\nError: DATABASE_URL is not set\n    at Timeout._onTimeout (/x/server.js:2:23)\n\nNode.js v26.0.0", 6); len(l) != 2 || l[1] != "Error: DATABASE_URL is not set" {
		t.Fatalf("%q", l)
	}
	if laneFolder("/a/app", "x") == laneFolder("/b/app", "x") {
		t.Fatal("two projects' versions share a folder")
	}
	ls := parseListeners("p10\nn127.0.0.1:3000\nn[::1]:3000\np11\nn*:5173\nn127.0.0.1:24678\n")
	if len(ls) != 3 || ls[0].open || !ls[1].open || ls[2].port != 24678 {
		t.Fatalf("%+v", ls)
	}
	// The start script is the app, not the server it runs; an agent's shell isn't.
	all := map[int]*proc{
		1: {pid: 1, pgid: 1, cmd: "/sbin/launchd"},
		2: {pid: 2, ppid: 1, pgid: 2, cmd: "/bin/bash -c source /x/shell-snapshots/a.sh && eval npm run dev", cwd: "/p"},
		3: {pid: 3, ppid: 2, pgid: 2, cmd: "npm run dev", cwd: "/p"},
		4: {pid: 4, ppid: 3, pgid: 2, cmd: "node /p/node_modules/.bin/next dev", cwd: "/p"},
	}
	if c := chainOf(4, all, "/p"); len(c) != 2 || c[0].pid != 3 {
		t.Fatalf("%+v", c)
	}
	if c := startCommand(proc{cmd: "node server.js --token abc123"}, "/nowhere"); c != "" {
		t.Fatalf("a secret would be saved: %s", c)
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "package.json"), []byte(`{"scripts":{"dev":"vite"}}`), 0o644)
	if g := suggestCommand(d, 0); g.Command != "npm run dev -- --port {port}" || g.Port != 5173 {
		t.Fatalf("%+v", g)
	}
	os.WriteFile(filepath.Join(d, ".env"), []byte("KEY=supersecret\n"), 0o600)
	if s := envRedactor(d).Replace("got supersecret"); s != "got [secret:KEY]" {
		t.Fatal(s)
	}
}
