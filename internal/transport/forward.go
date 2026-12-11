package transport

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// SameAuthority reports whether raw origin URL matches host case-insensitively.
func SameAuthority(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, host)
}

// ParseForwardPort parses a strict decimal TCP port (1..65535) without sign or leading zeros.
func ParseForwardPort(raw string) (int, bool) {
	if raw == "" || raw[0] == '0' || len(raw) > 5 {
		return 0, false
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, false
	}
	return port, true
}

// IsForwardNavigation recognizes a browser top-level page load for port-forward
// authentication redirects.
func IsForwardNavigation(r *http.Request) bool {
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

// ValidForwardNext admits only relative gateway paths under prefix so ticket
// redemption cannot redirect off the WebMux origin.
func ValidForwardNext(next, prefix string) bool {
	if !strings.HasPrefix(next, prefix) || strings.Contains(next, "//") || strings.ContainsAny(next, "\\\r\n") {
		return false
	}
	u, err := url.Parse(next)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil
}
