package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// runCenter starts a command center for a test and returns a client that
// already holds its cookie.
func runCenter(t *testing.T) (*center, *http.Client, string) {
	t.Helper()
	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	c := newCenter()
	c.opts.listenPort = 0 // any free port for phones
	srv, err := c.serve()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.shutdown(); srv.Close() })
	jar := &cookieJar{}
	cl := &http.Client{Jar: jar}
	resp, err := cl.Get(c.url())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return c, cl, fmt.Sprintf("http://127.0.0.1:%d", c.port)
}

func post(t *testing.T, cl *http.Client, url string, body any, headers map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", url, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Localplace", "1")
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestCenterNeedsTheSecret(t *testing.T) {
	c, cl, base := runCenter(t)

	// Without the cookie: nothing, not even the page.
	for _, p := range []string{"/", "/app.js", "/api/state"} {
		resp, err := http.Get(base + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("%s without cookie: %d", p, resp.StatusCode)
		}
	}
	// A wrong secret in the link doesn't set the cookie.
	jar := &cookieJar{}
	resp, _ := (&http.Client{Jar: jar}).Get(base + "/?t=wrong")
	resp.Body.Close()
	if len(jar.c) != 0 {
		t.Error("wrong secret set a cookie")
	}
	// With it: the page loads and the cookie is HttpOnly + SameSite=Strict.
	resp, err := cl.Get(base + "/api/state")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("state with cookie: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ = noFollow.Get(c.url())
	if ck := resp.Header.Get("Set-Cookie"); !strings.Contains(ck, "HttpOnly") || !strings.Contains(ck, "SameSite=Strict") {
		t.Errorf("cookie flags: %q", ck)
	}
	if resp.Header.Get("Location") != "/" {
		t.Error("secret should be dropped from the address bar")
	}
	// The ping that tells a second launch we're running reveals nothing.
	resp, _ = http.Get(base + "/ping")
	b, _ := io.ReadAll(resp.Body)
	if string(b) != "localplace command center" || strings.Contains(string(b), c.token) {
		t.Errorf("ping: %q", b)
	}
}

func TestCenterRejectsOtherHostsAndSites(t *testing.T) {
	c, cl, base := runCenter(t)

	// DNS rebinding: right IP, wrong Host header.
	req, _ := http.NewRequest("GET", base+"/api/state", nil)
	req.Host = fmt.Sprintf("evil.example:%d", c.port)
	resp, _ := cl.Do(req)
	if resp.StatusCode != 403 {
		t.Errorf("foreign Host: %d", resp.StatusCode)
	}
	req.Host = fmt.Sprintf("localhost:%d", c.port)
	resp, _ = cl.Do(req)
	if resp.StatusCode != 403 {
		t.Errorf("localhost Host: %d", resp.StatusCode)
	}

	// Changes need the custom header, JSON, and (if sent) our own Origin.
	if resp, _ := post(t, cl, base+"/api/quit", map[string]any{}, map[string]string{"X-Localplace": ""}); resp.StatusCode != 403 {
		t.Errorf("no custom header: %d", resp.StatusCode)
	}
	if resp, _ := post(t, cl, base+"/api/quit", map[string]any{}, map[string]string{"Content-Type": "text/plain"}); resp.StatusCode != 403 {
		t.Errorf("form-style content type: %d", resp.StatusCode)
	}
	if resp, _ := post(t, cl, base+"/api/quit", map[string]any{}, map[string]string{"Origin": "https://evil.example"}); resp.StatusCode != 403 {
		t.Errorf("foreign origin: %d", resp.StatusCode)
	}
	select {
	case <-c.quit:
		t.Fatal("a rejected request quit the command center")
	default:
	}
	// Strict CSP on every response.
	resp, _ = cl.Get(base + "/")
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP: %q", csp)
	}
}

func TestCenterSharesStopsAndForgets(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	c, cl, base := runCenter(t)

	resp, out := post(t, cl, base+"/api/share", map[string]any{"port": app}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("share: %d %v", resp.StatusCode, out)
	}
	shares := out["shares"].([]any)
	if len(shares) != 1 {
		t.Fatalf("shares: %v", shares)
	}
	sh := shares[0].(map[string]any)
	if sh["target"] != fmt.Sprintf("localhost:%d", app) || sh["appUp"] != true || !strings.HasPrefix(sh["qr"].(string), "<svg") {
		t.Fatalf("share info: %v", sh)
	}
	if sh["limit"].(float64) != 1 {
		t.Errorf("free limit should be 1 phone, got %v", sh["limit"])
	}

	// Pair a phone through the share's own link, then forget it.
	s := c.shares[app]
	phoneBase := fmt.Sprintf("http://127.0.0.1:%d", s.a.port)
	pair(t, phoneBase, s.a.state.pairingSecret(), "iPhone")
	resp, _ = cl.Get(base + "/api/state")
	var st stateInfo
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if len(st.Shares[0].Devices) != 1 || st.Shares[0].Devices[0].Name != "iPhone" {
		t.Fatalf("devices: %+v", st.Shares[0].Devices)
	}
	_, out = post(t, cl, base+"/api/forget", map[string]any{"port": app, "id": st.Shares[0].Devices[0].ID}, nil)
	if devs := out["shares"].([]any)[0].(map[string]any)["devices"].([]any); len(devs) != 0 {
		t.Errorf("after forget: %v", devs)
	}

	// Sharing the same app twice is harmless; stopping ends it and frees the phone port.
	post(t, cl, base+"/api/share", map[string]any{"port": app}, nil)
	_, out = post(t, cl, base+"/api/stop", map[string]any{"port": app}, nil)
	if out["shares"] != nil && len(out["shares"].([]any)) != 0 {
		t.Errorf("after stop: %v", out["shares"])
	}
	if _, err := http.Get(phoneBase + "/"); err == nil {
		t.Error("phone port still answering after stop")
	}

	// Bad input gives a clear error, not a crash.
	resp, out = post(t, cl, base+"/api/share", map[string]any{"port": 99999}, nil)
	if resp.StatusCode != 400 || out["error"] == nil {
		t.Errorf("bad port: %d %v", resp.StatusCode, out)
	}
	// The free version can't activate a license.
	resp, out = post(t, cl, base+"/api/activate", map[string]any{"key": "PP1.x.y"}, nil)
	if proActivate == nil && (resp.StatusCode != 400 || !strings.Contains(fmt.Sprint(out["error"]), "free version")) {
		t.Errorf("activate in free: %d %v", resp.StatusCode, out)
	}
}

func TestCenterQuitStopsEverything(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {})
	c, cl, base := runCenter(t)
	post(t, cl, base+"/api/share", map[string]any{"port": app}, nil)
	post(t, cl, base+"/api/quit", map[string]any{}, nil)
	<-c.quit
	if c.running() != 0 {
		t.Error("shares still running after quit")
	}
}

func TestDetectPortsAndQR(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {})
	got := detectPorts([]int{app, 1})
	if len(got) != 1 || got[0] != app {
		t.Errorf("detectPorts = %v, want [%d]", got, app)
	}
	svg := qrSVG("http://192.168.1.2:7777/?pp=abc")
	if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, "M") || strings.Contains(svg, "<script") {
		t.Errorf("qrSVG: %.80s", svg)
	}
}

func TestPNGToICO(t *testing.T) {
	ico := pngToICO([]byte{1, 2, 3})
	if len(ico) != 25 || ico[2] != 1 || ico[4] != 1 || ico[18] != 22 || ico[14] != 3 {
		t.Errorf("ico header: %v", ico[:22])
	}
}

func TestCleanURLLocal(t *testing.T) {
	s := &share{a: &app{target: target{scheme: "http", host: "localhost", port: 5173}}}
	if got := s.cleanURL(); got != "http://localhost:5173/" {
		t.Fatalf("cleanURL = %q", got)
	}
}
