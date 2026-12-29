//go:build linux || windows

package multigate

import (
	"net/http"
	"path"
	"regexp"
	"strings"
)

var sessionPage = regexp.MustCompile(`^/s/[a-z2-7]{8}$`)

// TerminalRoutes restricts the gateway to terminal operations and file transfers.
// Downloads use attachment endpoints, never inline snapshot previews.
func TerminalRoutes(r *http.Request) bool {
	p, m := r.URL.Path, r.Method
	read := m == "GET" || m == "HEAD"
	if read && sessionPage.MatchString(p) {
		return true
	}
	switch p {
	case "/", "/favicon.ico", "/icon.svg", "/apple-touch-icon.png", "/icon-192.png", "/icon-512.png", "/icon-maskable-512.png", "/icon-maskable.svg", "/manifest.webmanifest", "/_app/version.json":
		return read
	case "/api/capabilities", "/api/config", "/api/health":
		return read
	case "/api/uploads":
		return m == "POST"
	case "/api/fs/dirs":
		return read
	case "/api/sessions":
		return read || m == "POST"
	case "/api/settings":
		return read || m == "PATCH"
	case "/api/terminal/theme":
		return m == "POST"
	case "/api/launch-configs":
		return read
	case "/ws/sessions", "/ws/settings":
		return m == "GET" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	}
	if read && path.Clean(p) == p && !strings.Contains(p, "\\") &&
		(strings.HasPrefix(p, "/_app/immutable/") || strings.HasPrefix(p, "/fonts/") ||
			strings.HasPrefix(p, "/assets/") && strings.Count(p, "/") == 2) {
		switch path.Ext(p) {
		case ".js", ".mjs", ".bcmap", ".pfb", ".ttf", ".css", ".woff", ".woff2", ".png", ".jpg", ".jpeg", ".webp", ".svg", ".wasm":
			return true
		}
	}
	seg := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if len(seg) == 3 && seg[0] == "ws" && seg[1] == "s" && safeID(seg[2]) {
		return m == "GET" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	}
	if len(seg) == 3 && seg[0] == "api" && seg[1] == "launch-configs" && safeID(seg[2]) {
		return read
	}
	if len(seg) >= 3 && seg[0] == "api" && seg[1] == "sessions" && safeID(seg[2]) {
		if len(seg) == 3 {
			return read || m == "PATCH" || m == "DELETE"
		}
		if len(seg) == 5 {
			switch seg[3] {
			case "uploads":
				return seg[4] == "dir" && m == "POST"
			case "code":
				switch seg[4] {
				case "context", "tree", "files", "directory", "locate", "node", "archive":
					return read
				case "upload", "check", "mkdir":
					return m == "POST"
				}
			}
			return false
		}
		if len(seg) != 4 {
			return false
		}
		switch seg[3] {
		case "upload":
			return read || m == "POST"
		case "buffer", "output":
			return read
		case "input", "interrupt", "resize":
			return m == "POST"
		}
	}
	return false
}
func safeID(x string) bool {
	if len(x) == 0 || len(x) > 128 {
		return false
	}
	for _, c := range x {
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		if !letter && !digit && c != '_' && c != '-' {
			return false
		}
	}
	return true
}
