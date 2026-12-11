package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// target is where localplace forwards to. The free version shares an app on
// this computer; localplace Pro can also forward to other computers and to
// other localplaces.
type target struct {
	scheme string // http or https
	host   string // "localhost", an IP or a hostname
	port   int
	key    string // Pro: secret of the next localplace in a chain
}

// parseRemoteTarget is filled in by localplace Pro to accept targets on
// other computers. It is nil in the free version.
var parseRemoteTarget func(s string) (target, error)

// parseTarget accepts a port on this computer:
//
//	3000
//	:3000
//	localhost:3000, 127.0.0.1:3000
func parseTarget(s string) (target, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return target{}, fmt.Errorf("no port given")
	}
	if !strings.Contains(s, "://") {
		if p, err := parsePort(strings.TrimPrefix(s, ":")); err == nil {
			return target{scheme: "http", host: "localhost", port: p}, nil
		}
		if host, ps, err := net.SplitHostPort(s); err == nil && (host == "" || isLocalHost(host)) {
			p, err := parsePort(ps)
			if err != nil {
				return target{}, err
			}
			return target{scheme: "http", host: "localhost", port: p}, nil
		}
	}
	if parseRemoteTarget != nil {
		return parseRemoteTarget(s)
	}
	if strings.Contains(s, "://") || strings.Contains(s, ":") {
		return target{}, fmt.Errorf("%q is on another computer. Sharing apps on other computers and chaining localplaces are part of localplace Pro: https://localplace.dev/pro/", s)
	}
	return target{}, fmt.Errorf("%q is not a port. Example: localplace 3000", s)
}

func parsePort(s string) (int, error) {
	p, err := strconv.Atoi(s)
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("%q is not a port number (1-65535)", s)
	}
	return p, nil
}

func (t target) local() bool { return isLocalHost(t.host) }

// hostport is what the app should see in its Host header.
func (t target) hostport() string {
	return net.JoinHostPort(t.host, strconv.Itoa(t.port))
}

// String describes the target for people.
func (t target) String() string {
	if t.local() {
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
