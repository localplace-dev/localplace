package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// target is where localplace forwards to: an app on this computer, an app on
// another computer, or another localplace (a daisy chain).
type target struct {
	scheme string // http or https
	host   string // "localhost", an IP or a hostname
	port   int
	key    string // secret of the next localplace in a chain, if any
}

// parseTarget accepts:
//
//	3000                                  app on this computer
//	localhost:3000                        same
//	192.168.1.20:8080, nas.local:5000     app on another computer
//	http://192.168.1.20:7777/?pp=abc...   another localplace's link (chain)
func parseTarget(s string) (target, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return target{}, fmt.Errorf("no port given")
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return target{}, fmt.Errorf("%q is not a valid http:// link", s)
		}
		t := target{scheme: u.Scheme, host: u.Hostname(), key: u.Query().Get(tokenParam)}
		if p := u.Port(); p != "" {
			if t.port, err = parsePort(p); err != nil {
				return target{}, err
			}
		} else if u.Scheme == "https" {
			t.port = 443
		} else {
			t.port = 80
		}
		return t, nil
	}
	if p, err := parsePort(strings.TrimPrefix(s, ":")); err == nil {
		return target{scheme: "http", host: "localhost", port: p}, nil
	}
	host, ps, err := net.SplitHostPort(s)
	if err != nil {
		return target{}, fmt.Errorf("%q is not a port or address. Examples: 3000, 192.168.1.20:8080", s)
	}
	p, err := parsePort(ps)
	if err != nil {
		return target{}, err
	}
	if host == "" {
		host = "localhost"
	}
	return target{scheme: "http", host: host, port: p}, nil
}

func parsePort(s string) (int, error) {
	p, err := strconv.Atoi(s)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("%q is not a port number (1-65535)", s)
	}
	return p, nil
}

func (t target) local() bool   { return isLocalHost(t.host) }
func (t target) chained() bool { return t.key != "" }

// hostport is what the app should see in its Host header.
func (t target) hostport() string {
	return net.JoinHostPort(t.host, strconv.Itoa(t.port))
}

// String describes the target for people.
func (t target) String() string {
	switch {
	case t.chained():
		return fmt.Sprintf("the localplace at %s", t.hostport())
	case t.local():
		return fmt.Sprintf("localhost:%d", t.port)
	}
	return t.hostport()
}

// dial connects to the target. For "localhost" it tries IPv4 then IPv6,
// because Node 17+ often listens on ::1 only.
func (t target) dial(ctx context.Context) (net.Conn, error) {
	d := &net.Dialer{Timeout: 5 * time.Second}
	hosts := []string{t.host}
	if t.host == "localhost" {
		hosts = []string{"127.0.0.1", "::1"}
	}
	var firstErr error
	for _, h := range hosts {
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(h, strconv.Itoa(t.port)))
		if err == nil {
			return c, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return nil, firstErr
}

func (t target) up() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := t.dial(ctx)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func isLocalHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "0.0.0.0"
}
