package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func pair(t *testing.T, base, secret, ua string) *http.Cookie {
	t.Helper()
	req, _ := http.NewRequest("GET", base+"/?pp="+secret, nil)
	req.Header.Set("User-Agent", ua)
	resp, err := noRedirects().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 302 || len(resp.Cookies()) != 1 {
		t.Fatalf("pairing: status %d, cookies %v", resp.StatusCode, resp.Cookies())
	}
	return resp.Cookies()[0]
}

func get(t *testing.T, url string, c *http.Cookie) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if c != nil {
		req.AddCookie(c)
	}
	resp, err := noRedirects().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func serveState(t *testing.T, app int, st *state, roll time.Duration) *httptest.Server {
	t.Helper()
	h := newHandler(config{target: target{scheme: "http", host: "localhost", port: app}, state: st, lanOnly: true, listenPort: 7777})
	h.hooks.rollEvery = roll
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func TestDevicesRememberedAcrossRestart(t *testing.T) {
	t.Setenv("POCKETPORT_HOME", t.TempDir())
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	tg := target{scheme: "http", host: "localhost", port: app}

	st := loadState(tg, false)
	srv := serveState(t, app, st, 0)
	phone := pair(t, srv.URL, st.Pairing, "iPhone")
	laptop := pair(t, srv.URL, st.Pairing, "Macintosh")
	if phone.Value == st.Pairing || phone.Value == laptop.Value {
		t.Fatal("devices must get their own credentials, not the link secret")
	}
	srv.Close()

	// "Restart": load from disk, same secret and devices.
	st2 := loadState(tg, false)
	if st2.Pairing != st.Pairing || len(st2.Devices) != 2 {
		t.Fatalf("not remembered: %+v", st2)
	}
	srv2 := serveState(t, app, st2, 0)
	if resp, body := get(t, srv2.URL+"/", phone); body != "ok" {
		t.Fatalf("phone after restart: %d %q", resp.StatusCode, body)
	}

	// Forget just the phone.
	var phoneID string
	for _, d := range st2.Devices {
		if d.Name == "iPhone" {
			phoneID = d.ID
		}
	}
	if st2.forget(phoneID) != 1 {
		t.Fatal("forget failed")
	}
	if resp, _ := get(t, srv2.URL+"/", phone); resp.StatusCode != 401 {
		t.Errorf("forgotten phone got %d", resp.StatusCode)
	}
	if _, body := get(t, srv2.URL+"/", laptop); body != "ok" {
		t.Errorf("laptop should still work, got %q", body)
	}
}

func TestFreshSavesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("POCKETPORT_HOME", dir)
	st := loadState(target{scheme: "http", host: "localhost", port: 1}, true)
	st.addDevice("x", "1.2.3.4", false)
	st.save()
	if len(savedShares()) != 0 {
		t.Fatal("--fresh wrote to disk")
	}
}

func TestRotatePairingKeepsDevices(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	st := memState("first")
	srv := serveState(t, app, st, 0)
	phone := pair(t, srv.URL, "first", "iPhone")

	newSecret := st.rotatePairing()
	if _, body := get(t, srv.URL+"/", phone); body != "ok" {
		t.Errorf("paired phone lost access after rotation: %q", body)
	}
	if resp, _ := get(t, srv.URL+"/?pp=first", nil); resp.StatusCode != 401 {
		t.Errorf("old link still pairs: %d", resp.StatusCode)
	}
	// A paired phone opening its old bookmarked link is let in, not counted as an attack.
	if resp, _ := get(t, srv.URL+"/x?pp=first", phone); resp.StatusCode != 302 || resp.Header.Get("Location") != "/x" {
		t.Errorf("paired phone with old link: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	pair(t, srv.URL, newSecret, "Android")
}

func TestRollingCredentials(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	st := memState("s")
	srv := serveState(t, app, st, time.Nanosecond) // roll on every request
	old := pair(t, srv.URL, "s", "iPhone")

	resp, body := get(t, srv.URL+"/", old)
	if body != "ok" || len(resp.Cookies()) != 1 {
		t.Fatalf("expected a renewed cookie: %q %v", body, resp.Cookies())
	}
	renewed := resp.Cookies()[0]
	if renewed.Value == old.Value {
		t.Fatal("credential was not replaced")
	}
	// The old one still works during the grace period...
	if _, body := get(t, srv.URL+"/", old); body != "ok" {
		t.Errorf("old credential during grace: %q", body)
	}
	// ...and not after it.
	st.Devices[0].PrevUntil = time.Now().Add(-time.Second)
	if resp, _ := get(t, srv.URL+"/", old); resp.StatusCode != 401 {
		t.Errorf("old credential after grace: %d", resp.StatusCode)
	}
}

// A chain hop pairs once, survives the next pocketport rolling its key, and
// re-pairs by itself if it was forgotten there.
func TestChainPairsRollsAndRepairs(t *testing.T) {
	var seen http.Header
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { seen = r.Header.Clone(); io.WriteString(w, "end") })
	stB := memState("secretB")
	b := serveState(t, app, stB, time.Nanosecond)
	tg, _ := parseTarget(b.URL + "/?pp=secretB")
	a := startPocketportTo(t, tg, "")

	for i := 0; i < 3; i++ {
		if _, body := get(t, a.URL+"/", nil); body != "end" {
			t.Fatalf("request %d: %q", i, body)
		}
	}
	if len(stB.Devices) != 1 || !stB.Devices[0].Relay {
		t.Fatalf("B should have exactly one relay device, has %d", len(stB.Devices))
	}
	for _, k := range []string{keyHeader, deviceHeader, renewHeader} {
		if seen.Get(k) != "" {
			t.Errorf("app received %s", k)
		}
	}

	stB.forget("all")
	get(t, a.URL+"/", nil) // refused once, A drops its credential
	if _, body := get(t, a.URL+"/", nil); body != "end" {
		t.Fatalf("A did not re-pair: %q", body)
	}
	if n := len(stB.Devices); n != 1 {
		t.Errorf("B has %d devices after re-pair", n)
	}
}

func TestStatePathIsSafe(t *testing.T) {
	p := statePath(target{scheme: "http", host: "../../etc", port: 80})
	if strings.Contains(p, "..") {
		t.Fatalf("path escapes: %s", p)
	}
	_ = fmt.Sprint(p)
}
