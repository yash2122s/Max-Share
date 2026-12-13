package main

import (
	"context"
	"net"
	"strconv"
	"syscall"
	"time"
)

// A paired session belongs to both devices. Do not expose its credentials.
func (a *Engine) sessionPeerLocked() string {
	s := a.direct
	if s == nil || !s.QR || !s.Ready || s.Failure != "" || s.Addr == "" {
		return ""
	}
	if _, ok := a.cfg.Peers[s.Peer]; !ok {
		return ""
	}
	return s.Peer
}

type hotspotRoute struct {
	Handle  uint64
	Gateway string
	Proxy   int
}

func (r hotspotRoute) target(s *directSession, peer, addr string) string {
	if s == nil || s.Plan.Host || s.Failure != "" || s.Peer != peer || r.Handle == 0 || r.Proxy <= 0 ||
		addr != net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Proxy)) {
		return ""
	}
	ip := net.ParseIP(r.Gateway)
	if ip.To4() == nil || !ip.IsPrivate() || s.Plan.Port < 1 || s.Plan.Port > 65535 {
		return ""
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(s.Plan.Port))
}

// Keep the proxy address as a per-session connection pool key. Prefer a socket
// on the exact Network selected by Android, falling back to the bound Java
// tunnel. Both paths use the same mutually authenticated TLS connection.
func (a *Engine) peerDial(id string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		a.mu.Lock()
		s := a.direct
		var route hotspotRoute
		if s != nil {
			route = s.route
		}
		target := route.target(s, id, addr)
		a.mu.Unlock()
		if target != "" {
			d := net.Dialer{Timeout: 2 * time.Second, Control: func(_, _ string, raw syscall.RawConn) error { return bindHotspot(route.Handle, raw) }}
			c, err := d.DialContext(ctx, "tcp4", target)
			a.mu.Lock()
			if a.direct == s && s.route == route {
				s.native = err == nil
			}
			a.mu.Unlock()
			if err == nil {
				return c, nil
			}
		}
		return (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, network, addr)
	}
}
