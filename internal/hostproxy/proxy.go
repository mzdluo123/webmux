package hostproxy

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"path"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/transport"
)

const (
	wsProtocol      = "webmux"
	wsTokenProtocol = "webmux.token."
)

var errDownstreamAuthFailed = errors.New("remote host authentication failed")

// ServeHTTP handles /hosts/{hostId}/* requests after the primary middleware
// has checked host, origin, and (for /api/* and /ws/*) primary authentication.
func (a *Aggregator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hostID, subpath, ok := ParseHostPrefix(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	rh, exists := a.remotes[hostID]
	if !exists {
		http.NotFound(w, r)
		return
	}
	if !validProxyPath(r.URL.RawPath, "/hosts/"+hostID, subpath) {
		http.NotFound(w, r)
		return
	}
	if subpath == "/forward" || strings.HasPrefix(subpath, "/forward/") {
		a.serveForward(w, r, rh, subpath)
		return
	}
	if !isAllowedRemoteControlPath(subpath) {
		http.NotFound(w, r)
		return
	}
	// Clear the HTTP server's read timeout for WebSockets, uploads, and
	// long-lived streams proxied to the local downstream backend.
	if strings.HasPrefix(subpath, "/ws/") ||
		strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
		r.Method == http.MethodPost ||
		r.Method == http.MethodPut {
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	}
	rh.apiProxy.ServeHTTP(w, r)
}

func validProxyPath(rawPath, prefix, subpath string) bool {
	if rawPath != "" {
		if rawPath != prefix && !strings.HasPrefix(rawPath, prefix+"/") {
			return false
		}
		rawSub := strings.TrimPrefix(rawPath, prefix)
		if hasUnsafePathSegments(rawSub) {
			return false
		}
	}
	return !hasUnsafePathSegments(subpath)
}

func hasUnsafePathSegments(p string) bool {
	if strings.Contains(p, "//") || strings.Contains(p, "\\") {
		return true
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

func isAllowedRemoteControlPath(subpath string) bool {
	cleaned := path.Clean(subpath)
	if !isAllowedControlTarget(subpath) || !isAllowedControlTarget(cleaned) {
		return false
	}
	return true
}

var allowedRemoteAPIPrefixes = []string{
	"/api/sessions",
	"/api/hybrid-sessions",
	"/api/chat",
	"/api/handoff-previews",
	"/api/handoff-operations",
	"/api/repositories",
	"/api/projects",
	"/api/fs",
	"/api/launch-configs",
	"/api/agent-tools",
	"/api/forwards",
}

func isAllowedSessionWSPath(subpath string) bool {
	rest, ok := strings.CutPrefix(subpath, "/ws/s/")
	if !ok || rest == "" {
		return false
	}
	id, tail, hasSlash := strings.Cut(rest, "/")
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !hasSlash || tail == "chat"
}

func isAllowedControlTarget(subpath string) bool {
	// Only execution-environment endpoints are proxied to remote hosts.
	// Primary-owned control planes (auth, relay, push, hosts, tunnel,
	// tailscale, p2p, voice) and any unlisted path are denied by default.
	switch subpath {
	case "/api/health",
		"/api/capabilities",
		"/api/config",
		"/api/settings",
		"/api/terminal/theme",
		"/api/native-history",
		"/api/uploads",
		"/api/agent-quotas",
		"/ws/sessions",
		"/ws/repositories",
		"/ws/settings":
		return true
	}
	if subpath == "/api/forwards/tickets" || strings.HasPrefix(subpath, "/api/forwards/tickets/") {
		return false
	}
	if isAllowedSessionWSPath(subpath) {
		return true
	}
	for _, prefix := range allowedRemoteAPIPrefixes {
		if subpath == prefix || strings.HasPrefix(subpath, prefix+"/") {
			return true
		}
	}
	return false
}

func (a *Aggregator) newAPIProxy(rh *remoteHost) *httputil.ReverseProxy {
	prefix := "/hosts/" + rh.cfg.ID
	targetOrigin := rh.target.Scheme + "://" + rh.target.Host
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = rh.target.Scheme
			pr.Out.URL.Host = rh.target.Host
			pr.Out.URL.Path = stripHostPath(pr.In.URL.Path, prefix)
			if raw := pr.In.URL.RawPath; raw != "" && strings.HasPrefix(raw, prefix+"/") {
				pr.Out.URL.RawPath = stripHostPath(raw, prefix)
			} else {
				pr.Out.URL.RawPath = ""
			}
			pr.Out.Host = rh.target.Host
			stripInboundProxyHeaders(pr.Out.Header)
			// Downstream /api/* and /ws/* authenticate solely via Bearer / WS
			// subprotocol; never leak primary-origin cookies downstream.
			pr.Out.Header.Del("Cookie")
			if pr.In.Header.Get("Origin") != "" {
				pr.Out.Header.Set("Origin", targetOrigin)
			}
			if strings.HasPrefix(pr.Out.URL.Path, "/ws/") || strings.EqualFold(pr.In.Header.Get("Upgrade"), "websocket") {
				rewriteWSProtocolHeader(pr.Out.Header, rh.cfg.Token)
			} else if rh.cfg.Token != "" {
				pr.Out.Header.Set("Authorization", "Bearer "+rh.cfg.Token)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			res.Header.Del("Service-Worker-Allowed")
			res.Header.Del("X-WebMux-Frontend-Build")
			// Primary already authenticated the browser; translate a downstream
			// 401 (misconfigured/rotated hosts[].token) into 502 so the browser
			// does not log out of the primary instance in a loop.
			if res.StatusCode == http.StatusUnauthorized {
				return errDownstreamAuthFailed
			}
			return nil
		},
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		Transport:     newLoopbackTransport(),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, errDownstreamAuthFailed) {
				transport.Failure(w, http.StatusBadGateway, errDownstreamAuthFailed)
				return
			}
			transport.Failure(w, http.StatusBadGateway, errors.New("remote host unavailable"))
		},
	}
}

func stripHostPath(p, prefix string) string {
	trimmed := strings.TrimPrefix(p, prefix)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
		return "/" + trimmed
	}
	return trimmed
}

func stripInboundProxyHeaders(h http.Header) {
	h.Del("Authorization")
	h.Del("X-WebMux-CSRF")
	h.Del("X-WebMux-Step-Up")
	h.Del("X-WebMux-Host-Prefix")
	h.Del("Forwarded")
	for _, key := range sortedKeys(h) {
		if strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
			h.Del(key)
		}
	}
}

func rewriteWSProtocolHeader(h http.Header, token string) {
	values := h.Values("Sec-WebSocket-Protocol")
	var kept []string
	hasWebMux := false
	for _, line := range values {
		for offered := range strings.SplitSeq(line, ",") {
			item := strings.TrimSpace(offered)
			if item == "" || strings.HasPrefix(item, wsTokenProtocol) {
				continue
			}
			if item == wsProtocol {
				hasWebMux = true
			}
			kept = append(kept, item)
		}
	}
	if !hasWebMux {
		kept = append([]string{wsProtocol}, kept...)
	}
	if token != "" {
		kept = append(kept, wsTokenProtocol+base64.RawURLEncoding.EncodeToString([]byte(token)))
	}
	h.Set("Sec-WebSocket-Protocol", strings.Join(kept, ", "))
}

func stripWebMuxCookies(h http.Header, stripForward bool) {
	values := h.Values("Cookie")
	if len(values) == 0 {
		return
	}
	var kept []string
	for _, line := range values {
		for part := range strings.SplitSeq(line, ";") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			name, _, _ := strings.Cut(trimmed, "=")
			if isReservedWebMuxCookie(name, stripForward) {
				continue
			}
			kept = append(kept, trimmed)
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
}

func isReservedWebMuxCookie(name string, includeForward bool) bool {
	if name == "__Host-webmux-relay" || name == "__Host-webmux-relay-tx" {
		return true
	}
	return includeForward && name == forwardCookieName
}
