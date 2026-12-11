package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	// Reserved path prefix pocketport answers itself instead of forwarding.
	ctlPrefix = "/__pocketport/"
	pairPath  = ctlPrefix + "pair"

	// Chains: the next pocketport is paired once with its link secret
	// (keyHeader on pairPath), then every request carries the device
	// credential it handed back (deviceHeader).
	keyHeader    = "X-Pocketport-Key"
	deviceHeader = "X-Pocketport-Device"
	renewHeader  = "X-Pocketport-Renew"    // a rolled credential for a relay
	unpairHeader = "X-Pocketport-Unpaired" // the relay's credential is no longer valid

	// Every pocketport a request passes through adds its id here, so a chain
	// that loops back on itself is stopped instead of running forever.
	viaHeader = "X-Pocketport-Via"
	maxHops   = 8
)

// Wrong secrets allowed per device per minute before it must wait. Secrets
// have 120+ bits, so this is a courtesy against noise, not the real protection.
const maxFails = 10

type config struct {
	target     target
	state      *state // nil disables pairing (--no-auth)
	lanOnly    bool
	listenPort int // names the cookie; browsers share cookies across ports
}

type handler struct {
	cfg    config
	hooks  handlerHooks
	id     string
	cookie string
	proxy  *httputil.ReverseProxy

	chainMu    sync.Mutex
	chainCred  string
	pairClient *http.Client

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
	if cfg.state != nil {
		h.chainCred = cfg.state.chainCred()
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
			for _, k := range []string{keyHeader, deviceHeader, renewHeader, unpairHeader} {
				r.Out.Header.Del(k)
			}
			via := r.In.Header.Get(viaHeader)
			if via != "" {
				via += ","
			}
			r.Out.Header.Set(viaHeader, via+h.id)
		},
		ModifyResponse: func(resp *http.Response) error {
			if t.chained() {
				if renewed := resp.Header.Get(renewHeader); renewed != "" {
					h.setChainCred(renewed)
				}
				if resp.Header.Get(unpairHeader) != "" {
					h.setChainCred("") // pair again on the next request
				}
				resp.Header.Del(renewHeader)
				resp.Header.Del(unpairHeader)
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
			var pe *pairError
			switch {
			case errors.As(err, &pe):
				page(w, http.StatusBadGateway, "Chain link expired", pe.Error())
			case t.local():
				page(w, http.StatusBadGateway, "Your app isn't running",
					fmt.Sprintf("Nothing answered on localhost:%d on the computer. Start your app there, then refresh this page.", t.port))
			default:
				page(w, http.StatusBadGateway, "Can't reach the next computer",
					fmt.Sprintf("pocketport couldn't reach %s. Check that it's switched on, on the same network, and that the app (or pocketport) is running there.", t))
			}
		},
	}
	// Pair with the next pocketport just before a request goes out.
	if t.chained() {
		h.pairClient = &http.Client{Transport: transport, Timeout: 10 * time.Second}
		base := transport
		h.proxy.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if err := h.ensureChainCred(req.Context(), req.Header.Get(viaHeader)); err != nil {
				return nil, err
			}
			req.Header.Set(deviceHeader, h.currentChainCred())
			return base.RoundTrip(req)
		})
	}
	return h
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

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
	if h.hooks.before != nil && h.hooks.before(w, r) {
		return
	}

	st := h.cfg.state
	if st == nil {
		h.announce(ip, deviceName(r.UserAgent()))
		h.proxy.ServeHTTP(w, r)
		return
	}

	// Another pocketport pairing with this one.
	if r.URL.Path == pairPath {
		h.pairRelay(w, r, ip)
		return
	}

	// Another pocketport forwarding a request.
	if cred := r.Header.Get(deviceHeader); cred != "" {
		d, renewed := st.check(cred, ip.String(), h.hooks.rollEvery)
		if d == nil {
			h.fail(ip)
			w.Header().Set(unpairHeader, "1")
			page(w, http.StatusUnauthorized, "This chain link was removed",
				"The computer this goes through was forgotten here. Restart pocketport on it with this computer's current link.")
			return
		}
		if renewed != "" {
			w.Header().Set(renewHeader, renewed)
		}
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
			h.proxy.ServeHTTP(w, r)
			return
		}
	}
	page(w, http.StatusUnauthorized, "Scan the QR code",
		"This page is private. Open it by scanning the QR code shown on the computer running pocketport.")
}

func (h *handler) setCookie(w http.ResponseWriter, cred string) {
	http.SetCookie(w, &http.Cookie{
		Name: h.cookie, Value: cred, Path: "/",
		MaxAge:   400 * 24 * 3600, // browsers' maximum: survive restarts
		HttpOnly: true, Secure: h.hooks.secureCookie, SameSite: http.SameSiteLaxMode,
	})
}

func (h *handler) pairRelay(w http.ResponseWriter, r *http.Request, ip net.IP) {
	if !equal(r.Header.Get(keyHeader), h.cfg.state.pairingSecret()) {
		h.fail(ip)
		page(w, http.StatusUnauthorized, "Wrong chain link",
			"The pocketport before this one has an old link. Restart it with the link this computer shows now.")
		return
	}
	if h.hooks.allowPair != nil {
		if ok, why := h.hooks.allowPair(ip); !ok {
			page(w, http.StatusForbidden, "New devices are paused", why)
			return
		}
	}
	d, cred := h.cfg.state.addDevice("pocketport relay", ip.String(), true)
	h.paired(d)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"credential": cred})
}

// ---------------------------------------------------------------- chain client

type pairError struct{ msg string }

func (e *pairError) Error() string { return e.msg }

func (h *handler) currentChainCred() string {
	h.chainMu.Lock()
	defer h.chainMu.Unlock()
	return h.chainCred
}

func (h *handler) setChainCred(c string) {
	h.chainMu.Lock()
	h.chainCred = c
	h.chainMu.Unlock()
	if h.cfg.state != nil {
		h.cfg.state.setChainCred(c)
	}
}

// ensureChainCred pairs with the next pocketport once, using its link.
func (h *handler) ensureChainCred(ctx context.Context, via string) error {
	h.chainMu.Lock()
	defer h.chainMu.Unlock()
	if h.chainCred != "" {
		return nil
	}
	t := h.cfg.target
	req, _ := http.NewRequestWithContext(ctx, "GET", t.scheme+"://"+t.hostport()+pairPath, nil)
	req.Header.Set(keyHeader, t.key)
	if via != "" {
		req.Header.Set(viaHeader, via)
	} else {
		req.Header.Set(viaHeader, h.id)
	}
	resp, err := h.pairClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		return &pairError{"The next pocketport refused this computer's link. It was probably restarted with a new one, or set to refuse new devices. Copy its current link and restart pocketport here with it."}
	}
	var out struct{ Credential string }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Credential == "" {
		return &pairError{"The next computer answered, but not like a pocketport. Check the link."}
	}
	h.chainCred = out.Credential
	if h.cfg.state != nil {
		h.cfg.state.setChainCred(out.Credential)
	}
	return nil
}

// ---------------------------------------------------------------- bookkeeping

func (h *handler) paired(d *device) {
	what := d.Name
	if d.Relay {
		what = "another pocketport, relaying through here"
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
