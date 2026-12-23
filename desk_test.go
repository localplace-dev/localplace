//go:build !windows

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The desk: only apps that are open are served, only with the token; page
// errors are kept since the last load; asking for a fix hides secrets and
// isn't done twice.
func TestDesk(t *testing.T) {
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env"), []byte("API_KEY=supersecretvalue\n"), 0o600)
	id, err := saveApp("", dir, "echo key supersecretvalue is wrong; exit 3", freePort(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := runApp(id, false); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, id, "crashed")

	d, err := getDesk()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDesk)
	req := func(method, u, body string, ours bool) (int, string) {
		r, _ := http.NewRequest(method, u, strings.NewReader(body))
		if ours {
			r.Header.Set("X-Localplace", "1")
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if c, _ := req("GET", d.url("/desk/data/"+id), "", false); c != 404 {
		t.Fatalf("an app that isn't open was served: %d", c)
	}
	d.mu.Lock()
	d.open, d.focus = []string{id}, id
	d.mu.Unlock()
	if c, _ := req("GET", strings.Split(d.url("/desk/data/"+id), "?")[0], "", false); c != 403 {
		t.Fatalf("no token: %d", c)
	}
	if c, b := req("GET", d.url("/desk/state"), "", false); c != 200 || !strings.Contains(b, "/desk/errors/"+id) {
		t.Fatalf("%d %s", c, b)
	}
	ev := `{"events":[{"kind":"error","text":"old"},{"kind":"load","text":"/"},{"kind":"console","text":"boom"},{"kind":"console","text":"boom"},{"kind":"weird","text":"x"}]}`
	if c, _ := req("POST", d.url("/desk/errors/"+id), ev, false); c != 405 {
		t.Fatalf("another page could post: %d", c)
	}
	if _, b := req("GET", d.url("/desk/data/"+id), "", false); !strings.Contains(b, `"heard":false`) {
		t.Fatal("claims to know about a page that never reported")
	}
	req("POST", d.url("/desk/errors/"+id), ev, true)
	if _, b := req("GET", d.url("/desk/data/"+id), "", false); !strings.Contains(b, `"heard":true`) {
		t.Fatal(b)
	}
	if es := pageErrs(id); len(es) != 1 || es[0].Text != "boom" || es[0].Count != 2 {
		t.Fatalf("%+v", es)
	}

	if c, b := req("POST", d.url("/desk/act/"+id), `{"action":"ask"}`, true); c != 200 {
		t.Fatal(b)
	}
	asks := allAsks()
	if len(asks) != 1 || !strings.Contains(asks[0].Text, "[secret:API_KEY] is wrong") || strings.Contains(asks[0].Text, "supersecret") || !strings.Contains(asks[0].Text, "exit status 3") {
		t.Fatalf("%+v", asks[0])
	}
	if c, _ := req("POST", d.url("/desk/act/"+id), `{"action":"ask"}`, true); c != 400 {
		t.Fatal("asked twice")
	}
	_, b := req("GET", d.url("/desk/data/"+id), "", false)
	var got struct{ Ask *askItem }
	if json.Unmarshal([]byte(b), &got) != nil || got.Ask == nil {
		t.Fatal(b)
	}
}

// The page is loaded again when the app comes back, not when it goes down.
func TestDeskReload(t *testing.T) {
	d := &desk{}
	a := d.loadKey("x", true, 5000, 0)
	if d.loadKey("x", false, 0, 0) != a {
		t.Fatal("reloads when it goes down")
	}
	if d.loadKey("x", true, 9000, 0) == a || d.loadKey("x", true, 9000, 1) == d.loadKey("x", true, 9000, 0) {
		t.Fatal("doesn't reload")
	}
}
