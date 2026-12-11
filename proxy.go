package main

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	tokenParam = "pp"
	// A pocketport forwarding to another pocketport proves itself with this
	// header instead of a cookie.
	keyHeader = "X-Pocketport-Key"
	// Every pocketport a request passes through adds its id here, so a chain
	// that loops back on itself is stopped instead of running forever.
	viaHeader = "X-Pocketport-Via"
	maxHops   = 8
)

// Wrong links allowed per device per minute before it must wait. The secret
// has 120 bits, so this is a courtesy against noise, not the real protection.
const maxFails = 10

type config struct {
	target     target
	token      string // "" disables the secret link
	lanOnly    bool
	listenPort int // names the cookie; browsers share cookies across ports
}

type handler struct {
	cfg    config
	id     string
	cookie string
	proxy  *httputil.ReverseProxy

	seenMu sync.Mutex
	seen   map[string]bool
	failMu sync.Mutex
	fails  map[string]*failCount
}

type failCount struct {
	n     int
	since time.Time
}

func newHandler(cfg config) *handler {
	h := &handler{
		cfg:    cfg,
		id:     newToken()[:8],
		cookie: fmt.Sprintf("pocketport_%d", cfg.listenPort),
		seen:   map[string]bool{},
		fails:  map[string]*failCount{},
	}
	t := cfg.target
	hostHeader := t.hostport()
	if t.local() {
		hostHeader = fmt.Sprintf("localhost:%d", t.port)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) { return t.dial(ctx) }
	transport.DialTLSContext = nil

	h.proxy = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme = t.scheme
			r.Out.URL.Host = hostHeader
			// Look like a direct visitor so dev servers (Vite, Next, Django...)
			// don't reject the phone's Host or Origin.
			r.Out.Host = hostHeader
			origin := t.scheme + "://" + hostHeader
			if r.Out.Header.Get("Origin") != "" {
				r.Out.Header.Set("Origin", origin)
			}
			if ref := r.Out.Header.Get("Referer"); ref != "" {
				if u, err := url.Parse(ref); err == nil {
					u.Scheme, u.Host = t.scheme, hostHeader
					r.Out.Header.Set("Referer", u.String())
				}
			}
			stripCookie(r.Out, h.cookie)
			r.Out.Header.Del(keyHeader)
			if t.chained() {
				r.Out.Header.Set(keyHeader, t.key)
			}
			via := r.In.Header.Get(viaHeader)
			if via != "" {
				via += ","
			}
			r.Out.Header.Set(viaHeader, via+h.id)
		},
		ModifyResponse: func(resp *http.Response) error {
			// A redirect to the app's own address would send the phone to
			// itself or somewhere it can't reach: make it relative.
			if loc := resp.Header.Get("Location"); loc != "" {
				if u, err := url.Parse(loc); err == nil && u.Host != "" &&
					(isLocalHost(u.Hostname()) || u.Host == hostHeader || u.Hostname() == t.host) {
					u.Scheme, u.Host = "", ""
					resp.Header.Set("Location", u.String())
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if t.local() {
				page(w, http.StatusBadGateway, "Your app isn't running",
					fmt.Sprintf("Nothing answered on localhost:%d on the computer. Start your app there, then refresh this page.", t.port))
				return
			}
			page(w, http.StatusBadGateway, "Can't reach the next computer",
				fmt.Sprintf("pocketport couldn't reach %s. Check that it's switched on, on the same network, and that the app (or pocketport) is running there.", t))
		},
	}
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ip := remoteIP(r)
	if h.cfg.lanOnly && !isPrivate(ip) {
		page(w, http.StatusForbidden, "Blocked", "pocketport only accepts devices on your local network.")
		return
	}
	if via := r.Header.Get(viaHeader); via != "" {
		hops := strings.Split(via, ",")
		for _, id := range hops {
			if id == h.id {
				page(w, http.StatusLoopDetected, "The chain loops back on itself",
					"These pocketports forward to each other in a circle. Point the last one at the app instead.")
				return
			}
		}
		if len(hops) >= maxHops {
			page(w, http.StatusLoopDetected, "Chain too long", fmt.Sprintf("More than %d pocketports in a row.", maxHops))
			return
		}
	}

	if h.cfg.token == "" {
		h.announce(ip, r, false)
		h.proxy.ServeHTTP(w, r)
		return
	}

	// Another pocketport in a chain, holding this one's secret.
	if k := r.Header.Get(keyHeader); k != "" {
		if equal(k, h.cfg.token) {
			h.announce(ip, r, true)
			h.proxy.ServeHTTP(w, r)
			return
		}
		h.fail(ip)
		page(w, http.StatusUnauthorized, "Wrong chain link",
			"The pocketport before this one has an old link. Restart it with the link this computer shows now.")
		return
	}

	// First visit: the secret link carries ?pp=TOKEN. Swap it for a cookie and
	// redirect so the token doesn't stay in the address bar or reach the app.
	if q := r.URL.Query(); q.Has(tokenParam) {
		if !equal(q.Get(tokenParam), h.cfg.token) {
			if h.fail(ip) {
				page(w, http.StatusTooManyRequests, "Too many tries", "Wait a minute, then scan the QR code shown on your computer.")
				return
			}
			page(w, http.StatusUnauthorized, "That link is out of date", "Scan the QR code currently shown on your computer.")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: h.cookie, Value: h.cfg.token, Path: "/",
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
		q.Del(tokenParam)
		u := *r.URL
		u.RawQuery = q.Encode()
		h.announce(ip, r, false)
		http.Redirect(w, r, u.RequestURI(), http.StatusFound)
		return
	}

	if c, err := r.Cookie(h.cookie); err == nil && equal(c.Value, h.cfg.token) {
		h.proxy.ServeHTTP(w, r)
		return
	}
	page(w, http.StatusUnauthorized, "Scan the QR code",
		"This page is private. Open it by scanning the QR code shown on the computer running pocketport.")
}

func (h *handler) announce(ip net.IP, r *http.Request, relay bool) {
	key := ip.String()
	if relay {
		key += " relay"
	}
	h.seenMu.Lock()
	defer h.seenMu.Unlock()
	if h.seen[key] {
		return
	}
	h.seen[key] = true
	what := deviceName(r.UserAgent())
	if relay {
		what = "another pocketport, relaying for " + what
	}
	fmt.Printf("  %s  connected: %s (%s)\n", time.Now().Format("15:04:05"), ip, what)
}

// fail records a wrong secret and reports whether the device is over the limit.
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
