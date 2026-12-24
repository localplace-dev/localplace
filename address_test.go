package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The computer gets another address while localplace runs: the app's links
// and QR codes follow, without anyone restarting anything.
func TestLinksFollowTheAddress(t *testing.T) {
	var at atomic.Pointer[[]string]
	be := func(ips ...string) { at.Store(&ips) }
	be("10.1.10.206")
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	c := newCenter()
	c.opts.listenPort = 0
	c.opts.addrs = func() []string { return *at.Load() }
	port := startApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	if err := c.start(port); err != nil {
		t.Fatal(err)
	}
	if err := c.startPhoneHome(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.stop(port); c.stopPhoneHome() })
	c.mu.Lock()
	a := c.shares[port].a
	c.mu.Unlock()
	a.state.mu.Lock()
	a.state.Devices = append(a.state.Devices, &device{ID: "one", Name: "iPhone", LastSeen: time.Now()})
	a.state.mu.Unlock()

	shown := func() (string, string, string) {
		st := c.state()
		notes, _ := json.Marshal(st.Shares[0].Notes)
		return st.Shares[0].Links[0], st.Home.Links[0], string(notes) + st.Shares[0].QR
	}
	link, home, first := shown()
	if !strings.HasPrefix(link, "http://10.1.10.206:") || !strings.HasPrefix(home, "http://10.1.10.206:") || strings.Contains(first, "address changed") {
		t.Fatal(link, home)
	}

	be() // Wi-Fi drops for a moment: nothing to move to
	time.Sleep(addrsEvery + 500*time.Millisecond)
	if l, _, _ := shown(); l != link {
		t.Fatal("forgot its address while offline:", l)
	}

	be("10.1.10.244")
	var after string
	for end := time.Now().Add(3 * addrsEvery); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if link, home, after = shown(); strings.Contains(link, ".244:") && strings.Contains(home, ".244:") {
			break
		}
	}
	if link != strings.Replace(a.link("10.1.10.206"), ".206:", ".244:", 1) || !strings.HasPrefix(home, "http://10.1.10.244:") {
		t.Fatal("links stayed behind:", link, home)
	}
	if !strings.Contains(after, "address changed") {
		t.Fatal("didn't say to scan again")
	}

	// The phone is back: nothing left to say.
	a.state.mu.Lock()
	a.state.Devices[0].LastSeen = time.Now()
	a.state.mu.Unlock()
	if _, _, s := shown(); strings.Contains(s, "address changed") {
		t.Fatal("still says to scan again")
	}
}

func TestCheckAddrs(t *testing.T) {
	told := 0
	a := &app{ips: []string{"10.0.0.2"}}
	a.onMove = append(a.onMove, func([]string) { told++ })
	a.checkAddrs([]string{"10.0.0.2"})
	a.checkAddrs(nil)
	if told != 0 {
		t.Fatal("told about nothing")
	}
	a.checkAddrs([]string{"10.0.0.2", "172.16.0.9"}) // a VPN: one more link, phones are fine
	if told != 1 || !a.moved.IsZero() || !slices.Equal(a.addrs(), []string{"10.0.0.2", "172.16.0.9"}) {
		t.Fatal(told, a.moved, a.addrs())
	}
	a.checkAddrs([]string{"10.0.0.3"})
	if told != 2 || a.moved.IsZero() {
		t.Fatal("missed the move")
	}
}
