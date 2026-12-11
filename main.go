// pocketport: open a localhost app on your phone. One command, no account,
// no subscription, no cloud. Traffic stays on your own Wi-Fi.
//
//	pocketport 3000
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var version = "dev"

const tokenParam = "pp"

func main() {
	listenPort := flag.Int("listen", 7777, "port your phone connects to (falls back to a free port if taken)")
	allowAny := flag.Bool("allow-any-network", false, "accept devices outside private LAN ranges (not recommended)")
	noAuth := flag.Bool("no-auth", false, "disable the secret link (anyone on your Wi-Fi can open it)")
	showVersion := flag.Bool("version", false, "print version")
	flag.Usage = usage
	flag.Parse()

	if *showVersion {
		fmt.Println("pocketport", version)
		return
	}
	arg := flag.Arg(0)
	switch {
	case flag.NArg() > 1:
		usage()
		os.Exit(2)
	case flag.NArg() == 0 && isTerminal():
		// Double-clicked, or run with no arguments: just ask.
		arg = ask("Which localhost port do you want on your phone? (e.g. 3000): ")
	case flag.NArg() == 0:
		usage()
		os.Exit(2)
	}
	target, err := strconv.Atoi(strings.TrimPrefix(strings.TrimPrefix(arg, "localhost"), ":"))
	if err != nil || target < 1 || target > 65535 {
		fatal("%q is not a port number. Example: pocketport 3000", arg)
	}

	ln, err := listen(*listenPort, target)
	if err != nil {
		fatal("could not open a port for your phone: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	token := ""
	if !*noAuth {
		token = newToken()
	}

	h := newHandler(target, token, !*allowAny)
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second}

	printBanner(target, port, token)
	if !targetUp(target) {
		warn("Nothing is answering on localhost:%d yet. Start your app; pocketport will pick it up.", target)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		fmt.Println("\nStopped. The link no longer works.")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal("%v", err)
	}
}

func isTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func ask(prompt string) string {
	fmt.Print(prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line)
}

func usage() {
	fmt.Fprint(os.Stderr, `pocketport — open a localhost app on your phone.

Usage:
  pocketport <port> [options]

Example:
  pocketport 3000      then scan the QR code with your phone

Options:
`)
	flag.PrintDefaults()
}

// listen opens 0.0.0.0:want, or any free port if that one is taken.
func listen(want, target int) (net.Listener, error) {
	if want != target {
		if ln, err := net.Listen("tcp", fmt.Sprintf(":%d", want)); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", ":0")
}

func newToken() string {
	b := make([]byte, 15) // 120 bits
	if _, err := rand.Read(b); err != nil {
		fatal("no randomness available: %v", err)
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// ---------------------------------------------------------------- proxy

type handler struct {
	target  int
	token   string
	lanOnly bool
	cookie  string
	proxy   *httputil.ReverseProxy
	seenMu  sync.Mutex
	seen    map[string]bool
	failMu  sync.Mutex
	fails   map[string]*failCount
}

type failCount struct {
	n     int
	since time.Time
}

// Wrong links allowed per device per minute before it must wait. The secret
// has 120 bits, so this is a courtesy against noise, not the real protection.
const maxFails = 10

func newHandler(target int, token string, lanOnly bool) *handler {
	h := &handler{
		target:  target,
		token:   token,
		lanOnly: lanOnly,
		cookie:  fmt.Sprintf("pocketport_%d", target),
		seen:    map[string]bool{},
		fails:   map[string]*failCount{},
	}
	local := fmt.Sprintf("localhost:%d", target)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dialLocal(target)
	h.proxy = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme = "http"
			r.Out.URL.Host = local
			// Look like a local request so dev servers (Vite, Next, Django...)
			// don't reject the phone's Host or Origin.
			r.Out.Host = local
			if r.Out.Header.Get("Origin") != "" {
				r.Out.Header.Set("Origin", "http://"+local)
			}
			if ref := r.Out.Header.Get("Referer"); ref != "" {
				if u, err := url.Parse(ref); err == nil {
					u.Scheme, u.Host = "http", local
					r.Out.Header.Set("Referer", u.String())
				}
			}
			stripCookie(r.Out, h.cookie)
		},
		ModifyResponse: func(resp *http.Response) error {
			// Redirects to http://localhost:PORT/x would send the phone to itself.
			if loc := resp.Header.Get("Location"); loc != "" {
				if u, err := url.Parse(loc); err == nil && isLocalHost(u.Hostname()) {
					u.Scheme, u.Host = "", ""
					resp.Header.Set("Location", u.String())
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			page(w, http.StatusBadGateway, "Your app isn't running",
				fmt.Sprintf("Nothing answered on localhost:%d on the computer. Start your app there, then refresh this page.", target))
		},
	}
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ip := remoteIP(r)
	if h.lanOnly && !isPrivate(ip) {
		page(w, http.StatusForbidden, "Blocked", "pocketport only accepts devices on your local network.")
		return
	}
	if h.token == "" {
		h.announce(ip, r)
		h.proxy.ServeHTTP(w, r)
		return
	}

	// First visit: the secret link carries ?pp=TOKEN. Swap it for a cookie and
	// redirect so the token doesn't stay in the address bar or reach the app.
	if q := r.URL.Query(); q.Has(tokenParam) {
		if !equal(q.Get(tokenParam), h.token) {
			if h.fail(ip) {
				page(w, http.StatusTooManyRequests, "Too many tries", "Wait a minute, then scan the QR code shown on your computer.")
				return
			}
			page(w, http.StatusUnauthorized, "That link is out of date", "Scan the QR code currently shown on your computer.")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: h.cookie, Value: h.token, Path: "/",
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
		q.Del(tokenParam)
		u := *r.URL
		u.RawQuery = q.Encode()
		h.announce(ip, r)
		http.Redirect(w, r, u.RequestURI(), http.StatusFound)
		return
	}

	if c, err := r.Cookie(h.cookie); err == nil && equal(c.Value, h.token) {
		h.proxy.ServeHTTP(w, r)
		return
	}
	page(w, http.StatusUnauthorized, "Scan the QR code",
		"This page is private. Open it by scanning the QR code shown on the computer running pocketport.")
}

func (h *handler) announce(ip net.IP, r *http.Request) {
	key := ip.String()
	h.seenMu.Lock()
	defer h.seenMu.Unlock()
	if h.seen[key] {
		return
	}
	h.seen[key] = true
	fmt.Printf("  %s  device connected: %s (%s)\n", time.Now().Format("15:04:05"), key, deviceName(r.UserAgent()))
}

// fail records a wrong link and reports whether the device is over the limit.
func (h *handler) fail(ip net.IP) bool {
	h.failMu.Lock()
	defer h.failMu.Unlock()
	f := h.fails[ip.String()]
	if f == nil || time.Since(f.since) > time.Minute {
		f = &failCount{since: time.Now()}
		h.fails[ip.String()] = f
	}
	f.n++
	if f.n == 1 || f.n == maxFails {
		fmt.Printf("  %s  rejected a wrong link from %s\n", time.Now().Format("15:04:05"), ip)
	}
	return f.n > maxFails
}

// dialLocal reaches the app on 127.0.0.1 or ::1, whichever it listens on
// (Node 17+ binds "localhost" to ::1 only on many systems).
func dialLocal(port int) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 3 * time.Second}
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		var firstErr error
		for _, host := range []string{"127.0.0.1", "::1"} {
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
			if err == nil {
				return c, nil
			}
			if firstErr == nil {
				firstErr = err
			}
		}
		return nil, firstErr
	}
}

func targetUp(port int) bool {
	c, err := dialLocal(port)(context.Background(), "", "")
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func stripCookie(r *http.Request, name string) {
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name != name {
			r.AddCookie(c)
		}
	}
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func remoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func isPrivate(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip)
}

func isLocalHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "0.0.0.0"
}

func deviceName(ua string) string {
	switch {
	case strings.Contains(ua, "iPhone"):
		return "iPhone"
	case strings.Contains(ua, "iPad"):
		return "iPad"
	case strings.Contains(ua, "Android"):
		return "Android"
	case strings.Contains(ua, "Macintosh"):
		return "Mac"
	case strings.Contains(ua, "Windows"):
		return "Windows"
	case strings.Contains(ua, "Linux"):
		return "Linux"
	}
	return "unknown device"
}

func page(w http.ResponseWriter, code int, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html><meta name=viewport content="width=device-width,initial-scale=1">
<title>%s</title><body style="font:17px system-ui;max-width:28em;margin:20vh auto;padding:0 1.5em;color:#222">
<h2>%s</h2><p>%s</p><p style="color:#888;font-size:14px">pocketport</p>`, title, title, msg)
}

// ---------------------------------------------------------------- output

// lanAddrs lists this computer's private IPv4 addresses, likeliest Wi-Fi first.
func lanAddrs() []string {
	type cand struct {
		ip    string
		score int
	}
	var out []cand
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(ifc.Name)
		score := 0
		for _, bad := range []string{"docker", "veth", "br-", "vbox", "vmnet", "virtual", "wsl", "hyper-v", "utun", "tun", "tap", "zt", "tailscale", "awdl", "llw", "bridge"} {
			if strings.Contains(name, bad) {
				score -= 10
			}
		}
		for _, good := range []string{"wi-fi", "wifi", "wlan", "wlp", "en0", "ethernet", "eth", "enp"} {
			if strings.Contains(name, good) {
				score += 5
			}
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !ipn.IP.IsPrivate() {
				continue
			}
			s := score
			if strings.HasPrefix(ipn.IP.String(), "192.168.") {
				s += 2
			}
			out = append(out, cand{ipn.IP.String(), s})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	ips := make([]string, len(out))
	for i, c := range out {
		ips[i] = c.ip
	}
	return ips
}

func printBanner(target, port int, token string) {
	ips := lanAddrs()
	fmt.Printf("\n  pocketport %s — sharing localhost:%d with your local network\n\n", version, target)
	if len(ips) == 0 {
		warn("This computer doesn't seem to be on a Wi-Fi or wired network. Connect it (a phone hotspot works), then run again.")
		ips = []string{"127.0.0.1"}
	}
	link := func(ip string) string {
		u := fmt.Sprintf("http://%s:%d/", ip, port)
		if token != "" {
			u += "?" + tokenParam + "=" + token
		}
		return u
	}
	printQR(link(ips[0]))
	fmt.Printf("\n  Scan with your phone camera, or open:\n    %s\n", link(ips[0]))
	if len(ips) > 1 {
		fmt.Println("\n  If that doesn't load, try:")
		for _, ip := range ips[1:] {
			fmt.Printf("    %s\n", link(ip))
		}
	}
	fmt.Println("\n  Your phone must be on the same Wi-Fi as this computer.")
	if token != "" {
		fmt.Println("  The link is secret and stops working when you press Ctrl+C.")
	} else {
		warn("--no-auth is on: anyone on this network can open your app.")
	}
	if runtime.GOOS == "windows" {
		fmt.Println("  Windows: if a firewall prompt appears, allow \"Private networks\".")
	}
	fmt.Println("\n  Waiting for devices... (Ctrl+C to stop)")
	fmt.Println()
}

func warn(format string, a ...any) {
	fmt.Printf("  ! "+format+"\n", a...)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "pocketport: "+format+"\n", a...)
	if runtime.GOOS == "windows" && isTerminal() {
		ask("Press Enter to close.")
	}
	os.Exit(1)
}
