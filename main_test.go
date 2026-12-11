package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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

func startPocketport(t *testing.T, target int, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(newHandler(target, token, true))
	t.Cleanup(srv.Close)
	return srv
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
	pp := startPocketport(t, app, "secret123")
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
	if strings.Contains(gotCookie, "pocketport_") || !strings.Contains(gotCookie, "session=app-own") {
		t.Errorf("app saw Cookie %q", gotCookie)
	}
	if gotQuery != "x=1" {
		t.Errorf("app saw query %q", gotQuery)
	}
}

func TestTooManyWrongLinksThenRightOneStillWorks(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {})
	pp := startPocketport(t, app, "secret123")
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
	pp := startPocketport(t, app, "")
	resp, _ := noRedirects().Get(pp.URL + "/")
	if loc := resp.Header.Get("Location"); loc != "/login?next=/" {
		t.Fatalf("Location = %q, want /login?next=/", loc)
	}
}

func TestAppDownShowsFriendlyPage(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	pp := startPocketport(t, port, "")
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
	pp := startPocketport(t, app, "")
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
	h := newHandler(1, "", true)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "8.8.8.8:5555"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("got %d, want 403", w.Code)
	}
}
