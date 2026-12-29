//go:build linux || windows

package multigate

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

const mount = "/__webmux"

const disabledAuthStatusJSON = `{"state":"disabled","multiUser":true,"rpIdValid":false,"hasPasskeyForRpId":false,"passkeyCount":0,"sessionCount":1,"recoveryCodesRemaining":0}`

type authenticatedProxyKey struct{}

func serveDisabledAuthStatus(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(disabledAuthStatusJSON))
}

func validUser(s string) bool {
	if len(s) == 0 || len(s) > 128 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, c := range s {
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		if !letter && !digit && !strings.ContainsRune("_.@-", c) {
			return false
		}
	}
	return s != "root"
}

func fleetConfigText(v string, limit int) bool {
	if len(v) == 0 || len(v) > limit || strings.TrimSpace(v) != v {
		return false
	}
	return !strings.ContainsFunc(v, func(r rune) bool { return r <= 32 || r == 127 })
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
