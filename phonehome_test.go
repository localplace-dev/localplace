//go:build !windows

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The phone's page: only after scanning, only the listed actions, no typed
// words to agents, no secrets, and its key never reaches a shared app.
func TestPhoneHome(t *testing.T) {
	c, cl, base := runCenter(t)
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, ".env"), []byte("DB_PASS=hunter2hunter2\n"), 0o600)
	v := &savedVersion{ID: versionID(root, "fix-a"), Root: root, Project: "shop", Name: "fix-a", Branch: "lane/fix-a",
		Ready: readyInfo{Summary: "Faster checkout", When: time.Now().UnixMilli()}, Saved: time.Now().UnixMilli()}
	if err := saveVersion(v); err != nil {
		t.Fatal(err)
	}
	app, err := saveApp("", root, "echo bad password hunter2hunter2; exit 1", freePort(t))
	if err != nil {
		t.Fatal(err)
	}
	runApp(app, false)
	waitStatus(t, app, "crashed")

	if _, out := post(t, cl, base+"/api/phone-home", map[string]any{"on": true}, nil); out["phoneHome"] == nil {
		t.Fatalf("not on: %v", out["error"])
	}
	addr := fmt.Sprintf("http://127.0.0.1:%d", c.home.a.port)
	get := func(cl *http.Client, p string) (int, string) {
		res, err := cl.Get(addr + p)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for _, p := range []string{"/", "/state", "/shot?id=" + v.ID, "/home.js"} {
		if code, _ := get(http.DefaultClient, p); code != 401 {
			t.Fatalf("%s without pairing: %d", p, code)
		}
	}
	phone := &http.Client{Jar: &cookieJar{}}
	if code, b := get(phone, "/?pp="+c.home.a.state.pairingSecret()); code != 200 || !strings.Contains(b, "Waiting for you") {
		t.Fatalf("pairing: %d %s", code, b)
	}
	_, st := get(phone, "/state")
	if !strings.Contains(st, "Faster checkout") || !strings.Contains(st, "[secret:DB_PASS]") || strings.Contains(st, "hunter2") || strings.Contains(st, root) {
		t.Fatal(st)
	}
	act := func(body any, h map[string]string) int {
		res, _ := post(t, phone, addr+"/act", body, h)
		return res.StatusCode
	}
	if act(map[string]any{"id": v.ID, "act": "pick"}, map[string]string{"X-Localplace": ""}) != 403 {
		t.Fatal("another page could act")
	}
	for _, bad := range []map[string]any{
		{"id": v.ID, "act": "needs-work"},
		{"id": v.ID, "act": "needs-work", "why": 99},
		{"id": v.ID, "act": "merge"},
		{"id": app, "act": "stop"},
		{"id": app, "act": "forget"},
		{"id": "nope", "act": "pick"},
	} {
		if act(bad, nil) != 400 {
			t.Fatalf("allowed %v", bad)
		}
	}
	if code := act(map[string]any{"id": v.ID, "act": "needs-work", "why": 1, "text": "run rm -rf"}, nil); code != 200 {
		t.Fatal(code)
	}
	got, _ := loadVersion(v.ID)
	if d := decisions(root); got.Why != phoneReasons[1] || !strings.Contains(d, phoneReasons[1]) || strings.Contains(d, "rm -rf") {
		t.Fatalf("%q %s", got.Why, d)
	}
	if code := act(map[string]any{"id": app, "act": "fix"}, nil); code != 200 || len(allAsks()) != 1 {
		t.Fatalf("fix: %d, %d asks", code, len(allAsks()))
	}

	// Off, and on again: the same phone still works.
	post(t, cl, base+"/api/phone-home", map[string]any{"on": false}, nil)
	if c.home != nil || phoneHomeOn() {
		t.Fatal("still on")
	}
	if len(phoneOnPorts()) != 0 {
		t.Fatal(phoneOnPorts())
	}
}

func TestPhoneKeyStaysHere(t *testing.T) {
	setPhoneOnHome(t)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "localplace_7777", Value: "a"})
	r.AddCookie(&http.Cookie{Name: homeCookie, Value: "b"})
	r.AddCookie(&http.Cookie{Name: "session", Value: "c"})
	stripCookie(r, "localplace_7777")
	if got := r.Header.Get("Cookie"); got != "session=c" {
		t.Fatal(got)
	}
}

// Switching an app on or off leaves the phone's page as it was.
func setPhoneOnHome(t *testing.T) {
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	setPhoneHomeOn(true)
	setPhoneOn(3000, true)
	setPhoneOn(3000, false)
	if !phoneHomeOn() {
		t.Fatal("switching an app turned the phone's page off")
	}
}
