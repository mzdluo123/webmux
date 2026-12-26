//go:build linux

package multigate

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type authenticatedProxyKey struct{}

// WithVerifiedUnixProxy is for a listener whose accepted AF_UNIX connections
// already checked SO_PEERCRED against the configured reverse proxy kernel UID.
func WithVerifiedUnixProxy(c context.Context) context.Context {
	return context.WithValue(c, authenticatedProxyKey{}, true)
}

func parseIP(s string) netip.Addr {
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Addr{}
	}
	a = a.Unmap()
	if a.IsUnspecified() || a.IsMulticast() {
		return netip.Addr{}
	}
	return a
}
func trusted(ip netip.Addr, nets []netip.Prefix) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
func (g *Gateway) clientAddr(r *http.Request) netip.Addr {
	return requestClientAddr(r, g.opt.TrustedProxies)
}

func requestClientAddr(r *http.Request, proxies []netip.Prefix) netip.Addr {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	var peer netip.Addr
	if err == nil {
		peer = parseIP(h)
	}
	unixTrusted, _ := r.Context().Value(authenticatedProxyKey{}).(bool)
	if !unixTrusted && (!peer.IsValid() || peer.IsLoopback() || !trusted(peer, proxies)) {
		// Ignore spoofed forwarding fields on direct or untrusted connections.
		return peer
	}
	chain := r.Header.Values("X-Forwarded-For")
	if len(chain) != 1 || len(chain[0]) > 2048 {
		return netip.Addr{}
	}
	hops := strings.Split(chain[0], ",")
	if len(hops) > 16 {
		return netip.Addr{}
	}
	parsed := make([]netip.Addr, 0, len(hops))
	for _, raw := range hops {
		p := parseIP(strings.TrimSpace(raw))
		if !p.IsValid() {
			return netip.Addr{}
		}
		parsed = append(parsed, p)
	}
	// Trust only the chain appended by the directly verified right-most proxies.
	// A prefix before the nearest untrusted hop is client-controlled and irrelevant.
	for i := len(parsed) - 1; i >= 0; i-- {
		if !trusted(parsed[i], proxies) {
			return parsed[i]
		}
	}
	return netip.Addr{}
}
