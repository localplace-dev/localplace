package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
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

	a := &app{
		target: t, state: st, port: port, ips: lanAddrs(), done: make(chan struct{}),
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

// links are the addresses a phone can open, best first.
func (s *share) links() []string {
	ips := s.a.ips
	if len(ips) == 0 {
		ips = []string{"127.0.0.1"}
	}
	out := make([]string, len(ips))
	for i, ip := range ips {
		out[i] = s.a.link(ip)
	}
	return out
}
