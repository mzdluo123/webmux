package hostproxy

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func isDownstreamForwardAuthChallenge(res *http.Response) bool {
	if res.StatusCode == http.StatusUnauthorized {
		// Distinguish WebMux's downstream gatewayText 401 from forwarded dev
		// server 401s (JSON APIs, HTTP Basic Auth, etc.).
		return res.Header.Get("WWW-Authenticate") == "" &&
			strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") &&
			res.Header.Get("Cache-Control") == "no-store"
	}
	if res.StatusCode == http.StatusSeeOther {
		loc := res.Header.Get("Location")
		return loc == "/forward-auth" || strings.HasPrefix(loc, "/forward-auth?")
	}
	return false
}

func appendCookie(h http.Header, pair string) {
	if existing := h.Get("Cookie"); existing != "" {
		h.Set("Cookie", existing+"; "+pair)
	} else {
		h.Set("Cookie", pair)
	}
}

func rewriteRemoteForwardLocation(loc, targetOrigin, portPrefix, hostPrefix string) string {
	u, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	if u.IsAbs() {
		if !strings.EqualFold(u.Scheme+"://"+u.Host, targetOrigin) {
			return loc
		}
		u.Scheme, u.Host, u.User = "", "", nil
	} else if u.Host != "" || !strings.HasPrefix(u.Path, "/") {
		return loc
	}
	if u.Path == portPrefix || strings.HasPrefix(u.Path, portPrefix+"/") {
		u.Path = hostPrefix + u.Path
		if u.RawPath != "" {
			u.RawPath = hostPrefix + u.RawPath
		}
	}
	return u.String()
}

// rewriteRemoteForwardSetCookie isolates cookies emitted by a remote forwarded
// service under /hosts/<id>/forward/<port>/ and drops reserved WebMux cookies.
func rewriteRemoteForwardSetCookie(line, hostPrefix, portPrefix string) string {
	c, err := http.ParseSetCookie(line)
	if err != nil {
		return ""
	}
	if isReservedWebMuxCookie(c.Name, true) {
		return ""
	}
	c.Domain = ""
	fullPrefix := hostPrefix + portPrefix
	switch {
	case c.Path == "" || c.Path == "/":
		c.Path = fullPrefix + "/"
	case c.Path == fullPrefix || strings.HasPrefix(c.Path, fullPrefix+"/"):
	case c.Path == portPrefix || strings.HasPrefix(c.Path, portPrefix+"/"):
		c.Path = hostPrefix + c.Path
	case c.Path == "/forward" || strings.HasPrefix(c.Path, "/forward/"):
		c.Path = hostPrefix + c.Path
	default:
		c.Path = fullPrefix + "/" + strings.TrimPrefix(c.Path, "/")
	}
	return c.String()
}

func sameAuthority(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, host)
}

func parseForwardPort(raw string) (int, bool) {
	if raw == "" || raw[0] == '0' {
		return 0, false
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, false
	}
	return port, true
}

func isForwardNavigation(r *http.Request) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Dest")) {
	case "iframe", "frame", "embed", "object":
		return false
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode == "navigate"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func redirectRemoteForwardAuth(w http.ResponseWriter, r *http.Request, confirm bool) {
	prefix := "/forward-auth?next="
	if confirm {
		prefix = "/forward-auth?confirm=1&next="
	}
	http.Redirect(w, r, prefix+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
}

func validRemoteForwardNext(next, prefix string) bool {
	if !strings.HasPrefix(next, prefix) || strings.Contains(next, "//") || strings.ContainsAny(next, "\\\r\n") {
		return false
	}
	u, err := url.Parse(next)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil
}
