package api

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/rainchan/webmux/internal/transport"
)

// proxyHeaders are forwarded-client headers added by reverse proxies, tunnels,
// and edge gateways. Presence of any of these headers (even with an empty first
// value) disqualifies a request from direct-loopback trust.
var proxyHeaders = []string{
	"Forwarded",
	"Via",
	"X-Real-IP",
	"CF-Connecting-IP",
	"True-Client-IP",
	"Tailscale-User-Login",
	"X-Original-Forwarded-For",
}

func hasProxyHeaders(h http.Header) bool {
	for _, name := range proxyHeaders {
		if len(h.Values(name)) > 0 {
			return true
		}
	}
	for name := range h {
		if strings.HasPrefix(strings.ToLower(name), "x-forwarded-") {
			return true
		}
	}
	return false
}

// isDirectLoopback reports whether r arrived directly over TCP loopback from
// the local machine without passing through Relay, PublicOrigins, or a proxy.
func (s *Server) isDirectLoopback(r *http.Request) bool {
	if s.local {
		return true
	}
	if transport.IsTrustedRelay(r.Context()) {
		return false
	}
	if _, ok := relayPrincipal(r); ok {
		return false
	}
	if s.Public != nil && s.Public.HostAllowed(r.Host) {
		return false
	}
	if hasProxyHeaders(r.Header) {
		return false
	}
	ip := net.ParseIP(remoteIPKey(r.RemoteAddr))
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	host := authorityHostname(r.Host)
	if host == "" {
		return false
	}
	return isLoopbackHost(host)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func loopbackListenAddress(listen string) bool {
	if strings.TrimSpace(listen) == "" {
		return true
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	return isLoopbackHost(host)
}

// canUseLocalOnly reports whether the server and current request allow choosing
// local-only (passwordless loopback) mode.
func (s *Server) canUseLocalOnly(r *http.Request) bool {
	if !s.isDirectLoopback(r) {
		return false
	}
	if s.Config.Auth.RequireSetupCode {
		return false
	}
	if !loopbackListenAddress(s.Config.Listen) {
		return false
	}
	if s.Config.Tunnel.Enabled || s.Config.Tailscale.Enabled() || s.Config.Relay.Enabled {
		return false
	}
	return true
}

// requiresSetupClaim reports whether initial setup on this request must prove
// host ownership with the one-time setup code.
func (s *Server) requiresSetupClaim(r *http.Request) bool {
	if s.Config.Auth.RequireSetupCode {
		return true
	}
	return !s.isDirectLoopback(r)
}

// loopbackOriginAllowed accepts only an exact same-origin loopback browser
// Origin (or a loopback allowed_origins entry such as Vite dev server).
func (s *Server) loopbackOriginAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Host == "" || parsed.Path != "" || strings.ContainsAny(origin, "?#") || parsed.Scheme != "http" {
		return false
	}
	if !isLoopbackHost(parsed.Hostname()) {
		return false
	}
	if strings.EqualFold(parsed.Host, r.Host) {
		return true
	}
	for _, allowed := range s.Config.AllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

// sameOriginLoopbackAllowed enforces strict CSRF and CSWSH checks for
// credential-less direct-loopback requests (local-only mode and direct local setup).
func (s *Server) sameOriginLoopbackAllowed(r *http.Request) bool {
	if s.local {
		return true
	}
	site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	ws := isWebSocketPath(r.URL.Path) || strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket")
	mutation := ws || (r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions)
	if mutation {
		if site != "" && site != "same-origin" {
			return false
		}
		return s.loopbackOriginAllowed(r)
	}
	if site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if strings.TrimSpace(r.Header.Get("Origin")) != "" && !s.loopbackOriginAllowed(r) {
		return false
	}
	return true
}

// loopbackRedirectTarget returns a http://localhost[:port]... redirect URL when
// a browser navigates to a loopback IP literal (127.0.0.1 / ::1) on an
// uninitialized server, avoiding WebAuthn RP ID IP-literal friction seamlessly.
func (s *Server) loopbackRedirectTarget(r *http.Request) string {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return ""
	}
	if r.TLS != nil || !s.isDirectLoopback(r) {
		return ""
	}
	host := authorityHostname(r.Host)
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return ""
	}
	_, port, err := net.SplitHostPort(r.Host)
	targetHost := "localhost"
	if err == nil && port != "" {
		targetHost = net.JoinHostPort("localhost", port)
	}
	return "http://" + targetHost + r.URL.RequestURI()
}
