package featureapi

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/transport"
)

// trustedHostForwardPrefix reads the primary aggregator's /hosts/<id> prefix
// only when the gateway request arrived directly over loopback from a local
// aggregator (never via Official Relay, Tunnel/Tailscale public origins,
// non-loopback Host headers, or an intermediate reverse proxy).
func (s *Server) trustedHostForwardPrefix(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get(hostForwardPrefixHdr))
	if raw == "" {
		return ""
	}
	if transport.IsTrustedRelay(r.Context()) {
		return ""
	}
	if s.Public != nil && s.Public.HostAllowed(r.Host) {
		return ""
	}
	if !isLoopbackRemoteAddr(r.RemoteAddr) || !isLoopbackHostHeader(r.Host) {
		return ""
	}
	if hasInboundForwardedHeaders(r.Header) {
		return ""
	}
	id, ok := strings.CutPrefix(raw, "/hosts/")
	if !ok || !contract.ValidHostID(id) || strings.EqualFold(id, config.LocalHostID) {
		return ""
	}
	return "/hosts/" + id
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackHostHeader(hostHeader string) bool {
	host := strings.TrimSpace(hostHeader)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hasInboundForwardedHeaders(h http.Header) bool {
	if h.Get("Forwarded") != "" {
		return true
	}
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "x-forwarded-") {
			return true
		}
	}
	return false
}

func sameAuthority(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, host)
}

// localOrigin reports whether u names the upstream itself, as a dev server
// sees it: localhost or 127.0.0.1 on the forwarded port.
func localOrigin(raw string, port int) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host, p, err := net.SplitHostPort(u.Host)
	if err != nil || p != strconv.Itoa(port) {
		return false
	}
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1"
}

// rewriteLocation maps a redirect to the upstream back onto the gateway. A
// stripped forward also prefixes root-relative redirects unless the upstream
// already incorporated X-Forwarded-Prefix (publicPrefix or prefix).
func rewriteLocation(loc string, port int, prefix, publicPrefix string, strip bool) string {
	u, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	if u.IsAbs() {
		if !localOrigin(loc, port) {
			return loc
		}
		u.Scheme, u.Host, u.User = "", "", nil
	} else if u.Host != "" || !strings.HasPrefix(u.Path, "/") {
		// Scheme-relative or document-relative: leave as is.
		return loc
	}
	if strip {
		alreadyPublic := publicPrefix != prefix &&
			(u.Path == publicPrefix || strings.HasPrefix(u.Path, publicPrefix+"/"))
		alreadyLocal := u.Path == prefix || strings.HasPrefix(u.Path, prefix+"/")
		if !alreadyPublic && !alreadyLocal {
			u.Path = prefix + u.Path
			if u.RawPath != "" {
				u.RawPath = prefix + u.RawPath
			}
		}
	}
	return u.String()
}

// rewriteSetCookie scopes an upstream cookie to the forward: Domain is
// dropped and Path gains the prefix unless it already has it.
func rewriteSetCookie(line, prefix, publicPrefix string) string {
	c, err := http.ParseSetCookie(line)
	if err != nil {
		return line
	}
	c.Domain = ""
	switch {
	case c.Path == "" || c.Path == "/":
		c.Path = prefix + "/"
	case publicPrefix != prefix && (c.Path == publicPrefix || strings.HasPrefix(c.Path, publicPrefix+"/")):
	case c.Path == prefix || strings.HasPrefix(c.Path, prefix+"/"):
	default:
		c.Path = prefix + c.Path
	}
	return c.String()
}
