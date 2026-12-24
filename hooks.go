package main

import (
	"net"
	"net/http"
	"net/http/httputil"
	"sync"
	"time"
)

// Extension points. The free build leaves these empty. localplace Pro is built
// from this same code plus extra files that fill them in (see the
// localplace-pro repository), so the free version never carries Pro code.

// app is one running share, handed to Pro setup functions.
type app struct {
	target target
	state  *state // nil with --no-auth
	h      *handler
	port   int

	ipMu  sync.Mutex
	ips   []string  // this computer's addresses, best first: read them with addrs()
	moved time.Time // when they last changed while sharing

	// link is the address shown as the QR code for a given LAN IP.
	link func(ip string) string
	// wrapListener can replace the network listener (Pro: HTTPS).
	wrapListener func(net.Listener) net.Listener
	// bannerExtras are extra lines printed under the QR code.
	bannerExtras []string
	// liveExtras are more of those lines, made when they're shown because
	// they hold an address or a key that changes.
	liveExtras []func() []string
	// onMove runs after this computer's addresses changed.
	onMove []func(ips []string)
	// done is closed when the share stops, so Pro background work can end.
	done chan struct{}
}

var (
	edition = "free"
	// proSetup runs after flags are parsed and before serving starts.
	proSetup []func(*app)
	// subcommands maps "localplace <name> ..." to a function.
	subcommands = map[string]func(args []string){
		"devices": func([]string) { cmdDevices() },
		"forget": func(a []string) {
			id := ""
			if len(a) > 0 {
				id = a[0]
			}
			cmdForget(id)
		},
	}
)

// handlerHooks are the handler's extension points.
type handlerHooks struct {
	// rollEvery > 0 replaces each device's credential that often.
	rollEvery time.Duration
	// allowPair can refuse a new pairing, with a reason shown to the device.
	allowPair func(ip net.IP) (ok bool, why string)
	// before runs first on every request; returning true means handled.
	before func(w http.ResponseWriter, r *http.Request) bool
	// onPaired is told about each newly paired device.
	onPaired func(d *device)
	// onRejected is told about each wrong secret.
	onRejected func(ip net.IP)
	// secureCookie marks cookies HTTPS-only.
	secureCookie bool
	// maxDevices limits paired devices per share; 0 means no limit.
	maxDevices int

	// Forwarding hooks (Pro: other computers and chains).
	rewrite        func(*httputil.ProxyRequest)
	modifyResponse func(*http.Response)
	roundTrip      func(next http.RoundTripper, req *http.Request) (*http.Response, error)
	proxyError     func(w http.ResponseWriter, r *http.Request, err error) bool
}
