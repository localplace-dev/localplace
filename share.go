package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// shareOptions are the settings for one running share, from command-line
// flags or the command center.
type shareOptions struct {
	listenPort   int  // port the phone connects to
	explicitPort bool // listenPort was chosen by the user, not remembered
	fresh        bool // remember nothing
	noAuth       bool // no pairing
	allowAny     bool // accept devices outside private ranges
	cotest       func(w http.ResponseWriter, r *http.Request, d *device)
	serve        func(w http.ResponseWriter, r *http.Request, d *device) // answers paired devices itself; nothing is forwarded
	addrs        func() []string                                         // this computer's addresses; nil means look (tests move the computer)
	onMove       func(a *app)                                            // told when they change
}

func defaultShareOptions() shareOptions { return shareOptions{listenPort: 7777} }

// share is one app being shared with the local network.
type share struct {
	a    *app
	srv  *http.Server
	ln   net.Listener
	once sync.Once
	done chan struct{} // closed when serving stops
	err  error         // why serving stopped, if not Stop
}

// startShare opens the port for phones, runs Pro setup, and starts serving
// in the background.
func startShare(t target, o shareOptions) (*share, error) {
	var st *state
	if !o.noAuth {
		st = loadState(t, o.fresh)
	}
	// Reuse last time's port so bookmarks keep working, unless one was chosen.
	want := o.listenPort
	if st != nil && st.Port != 0 && !o.explicitPort {
		want = st.Port
	}
	ln, err := listen(want, t)
	if err != nil {
		return nil, fmt.Errorf("could not open a port for your phone: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if st != nil {
		st.Port = port
		st.save()
	}

	look := o.addrs
	if look == nil {
		look = lanAddrs
	}
	a := &app{
		target: t, state: st, port: port, ips: look(), done: make(chan struct{}),
		h: newHandler(config{target: t, state: st, lanOnly: !o.allowAny, listenPort: port, cotest: o.cotest, serve: o.serve}),
	}
	a.link = func(ip string) string {
		u := fmt.Sprintf("http://%s:%d/", ip, port)
		if st != nil {
			u += "?" + tokenParam + "=" + st.pairingSecret()
		}
		return u
	}
	for _, setup := range proSetup {
		setup(a)
	}
	if a.wrapListener != nil {
		ln = a.wrapListener(ln)
	}

	s := &share{a: a, ln: ln, done: make(chan struct{}),
		srv: &http.Server{Handler: a.h, ReadHeaderTimeout: 15 * time.Second}}
	go func() {
		err := s.srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.err = err
		}
		s.close()
	}()
	if o.onMove != nil {
		a.onMove = append(a.onMove, func([]string) { o.onMove(a) })
	}
	go a.watchAddrs(look)
	return s, nil
}

func (s *share) close() {
	s.once.Do(func() {
		if s.a.state != nil {
			s.a.state.save()
		}
		close(s.a.done)
		close(s.done)
	})
}

// Stop ends the share. Paired devices are remembered for next time.
func (s *share) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.srv.Shutdown(ctx)
	s.close()
}

// A router can give this computer another address at any time, most often
// while it sleeps, and moving to another network always does. Links, QR codes
// and Pro's certificate follow it.

const addrsEvery = 3 * time.Second

func (a *app) addrs() []string {
	a.ipMu.Lock()
	defer a.ipMu.Unlock()
	return append([]string(nil), a.ips...)
}

func (a *app) watchAddrs(look func() []string) {
	t := time.NewTicker(addrsEvery)
	defer t.Stop()
	for {
		select {
		case <-a.done:
			return
		case <-t.C:
			a.checkAddrs(look())
		}
	}
}

// checkAddrs takes in a new address. With no network at all it keeps the last
// one: Wi-Fi often comes back with the same.
func (a *app) checkAddrs(now []string) {
	a.ipMu.Lock()
	if len(now) == 0 || slices.Equal(now, a.ips) {
		a.ipMu.Unlock()
		return
	}
	// Only a new best address makes phones scan again; a VPN coming or going doesn't.
	if len(a.ips) > 0 && now[0] != a.ips[0] {
		a.moved = time.Now()
	}
	a.ips = now
	a.ipMu.Unlock()
	for _, fn := range a.onMove {
		fn(now)
	}
}

// notes are the lines shown under the QR code.
func (a *app) notes() []string {
	out := []string{}
	a.ipMu.Lock()
	moved := a.moved
	a.ipMu.Unlock()
	if !moved.IsZero() && a.state != nil {
		paired, back := a.state.devices(), false
		for _, d := range paired {
			back = back || d.LastSeen.After(moved)
		}
		if len(paired) > 0 && !back {
			out = append(out, "This computer's address changed at "+moved.Format("3:04 PM")+". Scan the code again on your phone: its old link and bookmarks don't reach this computer anymore.")
		}
	}
	for _, fn := range a.liveExtras {
		out = append(out, fn()...)
	}
	return append(out, a.bannerExtras...)
}

// links are the addresses a phone can open, best first.
func (s *share) links() []string {
	ips := s.a.addrs()
	if len(ips) == 0 {
		ips = []string{"127.0.0.1"}
	}
	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = s.a.link(ip)
	}
	return out
}
