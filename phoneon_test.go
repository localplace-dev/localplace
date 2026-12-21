package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The phone switch: on shares the app and stays on across a restart of the
// app; quitting doesn't turn it off; off stops it and keeps it off.
func TestPhoneSwitch(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) }))
	defer app.Close()
	port := app.Listener.Addr().(*net.TCPAddr).Port

	c, cl, base := runCenter(t)
	if r, out := post(t, cl, base+"/api/share", map[string]any{"port": port}, nil); r.StatusCode != 200 {
		t.Fatalf("turn on: %v", out)
	}
	apps := c.phoneApps()
	if len(apps) != 1 || apps[0].Port != port || !apps[0].On || !apps[0].AppUp {
		t.Fatalf("after on: %+v", apps)
	}

	// Quit and start again: it comes back on by itself.
	c.shutdown()
	if c.running() != 0 {
		t.Fatal("quit left it sharing")
	}
	if p := phoneOnPorts(); len(p) != 1 || p[0] != port {
		t.Fatalf("quitting changed the switch: %v", p)
	}
	c2 := newCenter()
	c2.opts.listenPort = 0
	c2.restorePhones()
	defer c2.shutdown()
	if c2.running() != 1 {
		t.Fatal("not back on after a restart")
	}

	// Off: stops, stays listed as off, and doesn't come back.
	if err := c2.switchPhone(port, false); err != nil {
		t.Fatal(err)
	}
	if c2.running() != 0 {
		t.Fatal("off left it sharing")
	}
	apps = c2.phoneApps()
	if len(apps) != 1 || apps[0].On {
		t.Fatalf("after off it should still be listed, off: %+v", apps)
	}
	c3 := newCenter()
	c3.restorePhones()
	defer c3.shutdown()
	if c3.running() != 0 {
		t.Fatal("came back on after being turned off")
	}
}
