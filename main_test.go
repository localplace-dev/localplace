package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// startApp runs a fake "localhost app" on 127.0.0.1 and returns its port.
func startApp(t *testing.T, h http.HandlerFunc) int {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

func startlocalplace(t *testing.T, port int, token string) *httptest.Server {
	t.Helper()
	return startlocalplaceTo(t, target{scheme: "http", host: "localhost", port: port}, token)
}

func startlocalplaceTo(t *testing.T, tg target, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(newHandler(config{target: tg, state: memState(token), lanOnly: true, listenPort: 7777}))
	t.Cleanup(srv.Close)
	return srv
}

// memState is an unsaved state with a known pairing secret ("" = no auth).
func memState(secret string) *state {
	if secret == "" {
		return nil
	}
	return &state{Pairing: secret}
}

func noRedirects() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func TestSecretLinkFlow(t *testing.T) {
	var gotHost, gotCookie, gotQuery string
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotCookie, gotQuery = r.Host, r.Header.Get("Cookie"), r.URL.RawQuery
		io.WriteString(w, "hello from my app")
	})
	pp := startlocalplace(t, app, "secret123")
	c := noRedirects()

	// No link, no entry.
	resp, _ := c.Get(pp.URL + "/")
	if resp.StatusCode != 401 {
		t.Fatalf("no token: got %d, want 401", resp.StatusCode)
	}

	// Wrong link.
	resp, _ = c.Get(pp.URL + "/?pp=nope")
	if resp.StatusCode != 401 {
		t.Fatalf("wrong token: got %d, want 401", resp.StatusCode)
	}

	// Right link: cookie set, redirected to a clean URL that keeps other params.
	resp, _ = c.Get(pp.URL + "/page?x=1&pp=secret123")
	if resp.StatusCode != 302 || resp.Header.Get("Location") != "/page?x=1" {
		t.Fatalf("right token: got %d -> %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatalf("expected one HttpOnly cookie, got %v", cookies)
	}

	// With the cookie: proxied, looking local, our cookie not leaked to the app.
	req, _ := http.NewRequest("GET", pp.URL+"/page?x=1", nil)
	req.AddCookie(cookies[0])
	req.AddCookie(&http.Cookie{Name: "session", Value: "app-own"})
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello from my app" {
		t.Fatalf("body = %q", body)
	}
	if gotHost != fmt.Sprintf("localhost:%d", app) {
		t.Errorf("app saw Host %q, want localhost", gotHost)
	}
	if strings.Contains(gotCookie, "localplace_7777") || !strings.Contains(gotCookie, "session=app-own") {
		t.Errorf("app saw Cookie %q", gotCookie)
	}
	if gotQuery != "x=1" {
		t.Errorf("app saw query %q", gotQuery)
	}
}

func TestTooManyWrongLinksThenRightOneStillWorks(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {})
	pp := startlocalplace(t, app, "secret123")
	c := noRedirects()
	var last int
	for i := 0; i < maxFails+1; i++ {
		resp, _ := c.Get(pp.URL + "/?pp=nope")
		last = resp.StatusCode
	}
	if last != 429 {
		t.Fatalf("after %d wrong tries got %d, want 429", maxFails+1, last)
	}
	resp, _ := c.Get(pp.URL + "/?pp=secret123")
	if resp.StatusCode != 302 {
		t.Fatalf("right link after wrong ones: got %d, want 302", resp.StatusCode)
	}
}

func TestLocalhostRedirectIsRewritten(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://localhost:3000/login?next=/", http.StatusFound)
	})
	pp := startlocalplace(t, app, "")
	resp, _ := noRedirects().Get(pp.URL + "/")
	if loc := resp.Header.Get("Location"); loc != "/login?next=/" {
		t.Fatalf("Location = %q, want /login?next=/", loc)
	}
}

func TestAppDownShowsFriendlyPage(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	pp := startlocalplace(t, port, "")
	resp, _ := http.Get(pp.URL + "/")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 502 || !strings.Contains(string(body), "isn't running") {
		t.Fatalf("got %d %q", resp.StatusCode, body)
	}
}

// Dev servers use WebSockets for live reload; the upgrade must pass through.
func TestWebSocketUpgrade(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "websocket" {
			http.Error(w, "want upgrade", 400)
			return
		}
		conn, rw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		rw.Flush()
		line, _ := rw.ReadString('\n')
		rw.WriteString("echo:" + line)
		rw.Flush()
	})
	pp := startlocalplace(t, app, "")
	conn, err := net.Dial("tcp", strings.TrimPrefix(pp.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "GET /hmr HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	br := bufio.NewReader(conn)
	status, _ := br.ReadString('\n')
	if !strings.Contains(status, "101") {
		t.Fatalf("status %q", status)
	}
	for {
		l, _ := br.ReadString('\n')
		if l == "\r\n" {
			break
		}
	}
	fmt.Fprint(conn, "ping\n")
	got, _ := br.ReadString('\n')
	if got != "echo:ping\n" {
		t.Fatalf("got %q", got)
	}
}

func TestIsPrivate(t *testing.T) {
	for ip, want := range map[string]bool{
		"192.168.1.20": true, "10.0.0.5": true, "172.16.3.4": true, "127.0.0.1": true,
		"169.254.1.1": true, "100.100.1.1": true, "fe80::1": true, "fd00::1": true,
		"8.8.8.8": false, "1.1.1.1": false, "2606:4700::1111": false,
	} {
		if got := isPrivate(net.ParseIP(ip)); got != want {
			t.Errorf("isPrivate(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestPublicDeviceBlocked(t *testing.T) {
	h := newHandler(config{target: target{scheme: "http", host: "localhost", port: 1}, lanOnly: true})
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "8.8.8.8:5555"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("got %d, want 403", w.Code)
	}
}

// phone → A → B → app, where B is a localplace with its own secret.
func TestDaisyChain(t *testing.T) {
	var seen http.Header
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		if r.URL.Path == "/go" {
			http.Redirect(w, r, fmt.Sprintf("http://localhost:%s/done", strings.Split(r.Host, ":")[1]), 302)
			return
		}
		io.WriteString(w, "app at the end of the chain")
	})
	b := startlocalplace(t, app, "secretB")
	tg, err := parseTarget(b.URL + "/?pp=secretB")
	if err != nil {
		t.Fatal(err)
	}
	a := startlocalplaceTo(t, tg, "secretA")

	// The phone opens A's link and follows redirects with a cookie jar.
	jar := &cookieJar{}
	c := &http.Client{Jar: jar}
	resp, err := c.Get(a.URL + "/?pp=secretA")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "app at the end of the chain" {
		t.Fatalf("body = %q (status %d)", body, resp.StatusCode)
	}
	if seen.Get(keyHeader) != "" {
		t.Error("the app received a localplace key header")
	}
	if hops := strings.Split(seen.Get(viaHeader), ","); len(hops) != 2 {
		t.Errorf("via = %q, want two hops", seen.Get(viaHeader))
	}

	// A redirect to localhost at the end comes back relative through both hops.
	resp, _ = (&http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(a.URL + "/go")
	if loc := resp.Header.Get("Location"); loc != "/done" {
		t.Errorf("Location = %q, want /done", loc)
	}

	// Without A's cookie the phone is turned away at A.
	resp, _ = http.Get(a.URL + "/")
	if resp.StatusCode != 401 {
		t.Errorf("no cookie: got %d, want 401", resp.StatusCode)
	}
}

func TestChainWithWrongKeyRejected(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret stuff") })
	b := startlocalplace(t, app, "secretB")
	tg, _ := parseTarget(b.URL + "/?pp=OLDKEY")
	a := startlocalplaceTo(t, tg, "")
	resp, _ := http.Get(a.URL + "/")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 502 || !strings.Contains(string(body), "Chain link expired") || strings.Contains(string(body), "secret stuff") {
		t.Fatalf("got %d %q", resp.StatusCode, body)
	}
}

// Two localplaces pointed at each other must not forward forever.
func TestLoopDetected(t *testing.T) {
	var aHandler http.Handler
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { aHandler.ServeHTTP(w, r) }))
	defer a.Close()
	aPort := a.Listener.Addr().(*net.TCPAddr).Port
	b := startlocalplaceTo(t, target{scheme: "http", host: "127.0.0.1", port: aPort}, "")
	bPort := b.Listener.Addr().(*net.TCPAddr).Port
	aHandler = newHandler(config{target: target{scheme: "http", host: "127.0.0.1", port: bPort}, lanOnly: true})

	resp, err := http.Get(a.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusLoopDetected {
		t.Fatalf("got %d, want 508", resp.StatusCode)
	}
}

// Relay to an app on "another computer" (here: 127.0.0.1 by address).
func TestRemoteTarget(t *testing.T) {
	var host string
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) { host = r.Host; io.WriteString(w, "remote app") })
	tg, _ := parseTarget(fmt.Sprintf("127.0.0.1:%d", app))
	pp := startlocalplaceTo(t, tg, "")
	resp, _ := http.Get(pp.URL + "/")
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "remote app" {
		t.Fatalf("body %q", body)
	}
	if host != fmt.Sprintf("localhost:%d", app) {
		t.Errorf("Host %q", host)
	}

	// A remote computer that doesn't answer gets a clear page, not a crash.
	// The free port comes from 127.0.0.1: macOS has no 127.0.0.2 to listen on,
	// but 127.0.0.2 still counts as "another computer" and refuses or times out.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().(*net.TCPAddr).Port
	l.Close()
	tg, _ = parseTarget(fmt.Sprintf("127.0.0.2:%d", closed))
	pp = startlocalplaceTo(t, tg, "")
	resp, _ = http.Get(pp.URL + "/")
	body, _ = io.ReadAll(resp.Body)
	if resp.StatusCode != 502 || !strings.Contains(string(body), "Can't reach the next computer") {
		t.Fatalf("unreachable: got %d %q", resp.StatusCode, body)
	}
}

func TestParseTarget(t *testing.T) {
	cases := map[string]target{
		"3000":                       {scheme: "http", host: "localhost", port: 3000},
		":3000":                      {scheme: "http", host: "localhost", port: 3000},
		"localhost:5173":             {scheme: "http", host: "localhost", port: 5173},
		"192.168.1.20:8080":          {scheme: "http", host: "192.168.1.20", port: 8080},
		"nas.local:5000":             {scheme: "http", host: "nas.local", port: 5000},
		"[fe80::1]:80":               {scheme: "http", host: "fe80::1", port: 80},
		"http://10.0.0.2:7777/?pp=k": {scheme: "http", host: "10.0.0.2", port: 7777, key: "k"},
		"https://box.lan":            {scheme: "https", host: "box.lan", port: 443},
	}
	for in, want := range cases {
		got, err := parseTarget(in)
		if err != nil || got != want {
			t.Errorf("parseTarget(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "99999", "ftp://x", "host:abc"} {
		if _, err := parseTarget(bad); err == nil {
			t.Errorf("parseTarget(%q) should fail", bad)
		}
	}
}

func TestFlagsFirst(t *testing.T) {
	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	flag.Int("listen", 0, "")
	flag.Duration("rotate", 0, "")
	flag.Bool("fresh", false, "")
	got := strings.Join(flagsFirst([]string{"3000", "-listen", "8000", "--fresh", "-rotate", "3s", "-listen=9"}), " ")
	if got != "-listen 8000 --fresh -rotate 3s -listen=9 3000" {
		t.Errorf("got %q", got)
	}
}

// cookieJar is a minimal jar that ignores ports and paths, like browsers do for ports.
type cookieJar struct{ c []*http.Cookie }

func (j *cookieJar) SetCookies(_ *url.URL, cs []*http.Cookie) { j.c = append(j.c, cs...) }
func (j *cookieJar) Cookies(*url.URL) []*http.Cookie          { return j.c }
