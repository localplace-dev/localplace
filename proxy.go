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
	// Reserved path prefix localplace answers itself instead of forwarding.
	ctlPrefix  = "/__localplace/"
	cotestPath = ctlPrefix + "test"
)

// freeDeviceLimit is how many devices the free version pairs per share.
const freeDeviceLimit = 1

// Wrong secrets allowed per device per minute before it must wait. Secrets
// have 120+ bits, so this is a courtesy against noise, not the real protection.
const maxFails = 10

type config struct {
	target     target
	state      *state // nil disables pairing (--no-auth)
	lanOnly    bool
	listenPort int // names the cookie; browsers share cookies across ports
	// cotest serves /__localplace/test for a paired device (lanes only).
	cotest func(w http.ResponseWriter, r *http.Request, d *device)
	// serve answers paired devices itself instead of forwarding (phonehome.go).
	serve func(w http.ResponseWriter, r *http.Request, d *device)
}

type handler struct {
	cfg    config
	hooks  handlerHooks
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
		cookie: fmt.Sprintf("localplace_%d", cfg.listenPort),
		seen:   map[string]bool{},
		fails:  map[string]*failCount{},
	}
	h.hooks.maxDevices = freeDeviceLimit
	if cfg.serve != nil {
		h.cookie = homeCookie
	}
	t := cfg.target
	hostHeader := t.hostport()
	if t.local() {
		hostHeader = fmt.Sprintf("localhost:%d", t.port)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) { return t.dial(ctx) }

	h.proxy = &httputil.ReverseProxy{
		// Pro can wrap the transport (chaining) after the handler is built.
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if h.hooks.roundTrip != nil {
				return h.hooks.roundTrip(transport, req)
			}
			return transport.RoundTrip(req)
		}),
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
			if h.hooks.rewrite != nil {
				h.hooks.rewrite(r)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if h.hooks.modifyResponse != nil {
				h.hooks.modifyResponse(resp)
			}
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
			if h.hooks.proxyError != nil && h.hooks.proxyError(w, r, err) {
				return
			}
			if t.local() {
				page(w, http.StatusBadGateway, "Your app isn't running",
					fmt.Sprintf("Nothing answered on localhost:%d on the computer. Start your app there, then refresh this page.", t.port))
				return
			}
			page(w, http.StatusBadGateway, "Can't reach the next computer",
				fmt.Sprintf("localplace couldn't reach %s. Check that it's switched on, on the same network, and that the app (or localplace) is running there.", t))
		},
	}
	return h
}

// relayedKey marks a request that came in through the team relay.
type relayedKey struct{}

// serveRelayed serves a request that arrived through the team relay: it is
// treated like a device on the network (the relay already checked the host's
// license; pairing and the device cookie still apply) and marked as relayed.
func (h *handler) serveRelayed(w http.ResponseWriter, r *http.Request) {
	r.Header.Set(relayHeader, "1")
	r.RemoteAddr = "127.0.0.1:0"
	h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), relayedKey{}, true)))
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only Pro's relay client marks relayed requests, after this point (see
	// serveRelayed); a browser sending the header itself gets it removed.
	if r.Context().Value(relayedKey{}) == nil {
		r.Header.Del(relayHeader)
	}
	ip := remoteIP(r)
	if h.cfg.lanOnly && !isPrivate(ip) {
		page(w, http.StatusForbidden, "Blocked", "localplace only accepts devices on your local network.")
		return
	}
	if h.hooks.before != nil && h.hooks.before(w, r) {
		return
	}

	st := h.cfg.state
	if st == nil {
		h.announce(ip, deviceName(r.UserAgent()))
		h.proxy.ServeHTTP(w, r)
		return
	}

	// First visit: the QR link carries ?pp=SECRET. Swap it for this device's
	// own credential in a cookie, and redirect so the secret doesn't stay in
	// the address bar or reach the app.
	if q := r.URL.Query(); q.Has(tokenParam) {
		if !equal(q.Get(tokenParam), st.pairingSecret()) {
			// Already paired? Then an old link (a bookmark) is harmless.
			if c, err := r.Cookie(h.cookie); err == nil {
				if d, _ := st.check(c.Value, ip.String(), 0); d != nil {
					q.Del(tokenParam)
					u := *r.URL
					u.RawQuery = q.Encode()
					http.Redirect(w, r, u.RequestURI(), http.StatusFound)
					return
				}
			}
			if h.fail(ip) {
				page(w, http.StatusTooManyRequests, "Too many tries", "Wait a minute, then scan the QR code shown on your computer.")
				return
			}
			page(w, http.StatusUnauthorized, "That link is out of date", "Scan the QR code currently shown on your computer.")
			return
		}
		if h.hooks.maxDevices > 0 && st.deviceCount() >= h.hooks.maxDevices {
			fmt.Printf("  %s  refused another device from %s: the free version pairs one phone\n", time.Now().Format("15:04:05"), ip)
			page(w, http.StatusForbidden, "This computer already has a paired phone",
				"The free version of localplace pairs one phone per app. On the computer, run <b>localplace forget all</b> to unpair the other phone, then scan again. For more devices, get localplace Pro at localplace.dev/pro")
			return
		}
		if h.hooks.allowPair != nil {
			if ok, why := h.hooks.allowPair(ip); !ok {
				page(w, http.StatusForbidden, "New devices are paused", why)
				return
			}
		}
		d, cred := st.addDevice(deviceName(r.UserAgent()), ip.String(), false)
		h.setCookie(w, cred)
		h.paired(d)
		q.Del(tokenParam)
		u := *r.URL
		u.RawQuery = q.Encode()
		http.Redirect(w, r, u.RequestURI(), http.StatusFound)
		return
	}

	if c, err := r.Cookie(h.cookie); err == nil {
		if d, renewed := st.check(c.Value, ip.String(), h.hooks.rollEvery); d != nil {
			if renewed != "" {
				h.setCookie(w, renewed)
			}
			// The co-test page: only for a device that's paired with this lane.
			if h.cfg.cotest != nil && (r.URL.Path == cotestPath || strings.HasPrefix(r.URL.Path, cotestPath+"/")) {
				h.cfg.cotest(w, r, d)
				return
			}
			if h.cfg.serve != nil {
				h.cfg.serve(w, r, d)
				return
			}
			h.proxy.ServeHTTP(w, r)
			return
		}
	}
	page(w, http.StatusUnauthorized, "Scan the QR code",
		"This page is private. Open it by scanning the QR code shown on the computer running localplace.")
}

func (h *handler) setCookie(w http.ResponseWriter, cred string) {
	http.SetCookie(w, &http.Cookie{
		Name: h.cookie, Value: cred, Path: "/",
		MaxAge:   400 * 24 * 3600, // browsers' maximum: survive restarts
		HttpOnly: true, Secure: h.hooks.secureCookie, SameSite: http.SameSiteLaxMode,
	})
}

// ---------------------------------------------------------------- bookkeeping

func (h *handler) paired(d *device) {
	what := d.Name
	if d.Relay {
		what = "another localplace, relaying through here"
	}
	fmt.Printf("  %s  paired: %s (%s)  id %s\n", time.Now().Format("15:04:05"), d.IP, what, d.ID)
	if h.hooks.onPaired != nil {
		h.hooks.onPaired(d)
	}
}

func (h *handler) announce(ip net.IP, what string) {
	key := ip.String()
	h.seenMu.Lock()
	defer h.seenMu.Unlock()
	if h.seen[key] {
		return
	}
	h.seen[key] = true
	fmt.Printf("  %s  connected: %s (%s)\n", time.Now().Format("15:04:05"), ip, what)
}

// fail records a wrong secret and reports whether the device is over the limit.
func (h *handler) fail(ip net.IP) bool {
	if h.hooks.onRejected != nil {
		h.hooks.onRejected(ip)
	}
	h.failMu.Lock()
	defer h.failMu.Unlock()
	f := h.fails[ip.String()]
	if f == nil || time.Since(f.since) > time.Minute {
		f = &failCount{since: time.Now()}
		h.fails[ip.String()] = f
	}
	f.n++
	if f.n == 1 || f.n == maxFails {
		fmt.Printf("  %s  rejected a wrong secret from %s\n", time.Now().Format("15:04:05"), ip)
	}
	return f.n > maxFails
}

// stripCookie keeps localplace's own cookies from the app. Browsers send a
// computer's cookies to all its ports, so the one for the phone's page goes too.
func stripCookie(r *http.Request, name string) {
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name != name && c.Name != homeCookie {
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
<h2>%s</h2><p>%s</p><p style="color:#888;font-size:14px">localplace</p>`, title, title, msg)
}
