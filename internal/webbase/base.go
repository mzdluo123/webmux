// Package webbase owns WebMux's explicitly configured public path prefix.
package webbase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"path"
	"strings"
)

type Prefix string
type key struct{}

// For trusted internal workers only; the external gateway always overwrites it.
const WorkerHeader = "X-WebMux-Internal-Base"

func WithPrefix(r *http.Request, p Prefix) *http.Request {
	if p == "" {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), key{}, p))
}

func FromRequest(r *http.Request) Prefix {
	p, _ := r.Context().Value(key{}).(Prefix)
	return p
}

// Parse accepts root or a canonical sequence of public path segments. One
// trailing slash is accepted for configuration; the normalized value omits it.
func Parse(s string) (Prefix, error) {
	if s == "" || s == "/" {
		return "", nil
	}
	s = strings.TrimSuffix(s, "/")
	if !strings.HasPrefix(s, "/") || len(s) > 256 || path.Clean(s) != s {
		return "", errors.New("invalid WebMux base path")
	}
	for _, segment := range strings.Split(s[1:], "/") {
		if segment == "" || strings.HasPrefix(segment, ".") {
			return "", errors.New("invalid WebMux base path")
		}
		for _, c := range segment {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~') {
				return "", errors.New("invalid WebMux base path")
			}
		}
	}
	return Prefix(s), nil
}

func (p Prefix) URL(internal string) string { return string(p) + internal }

// Handler is a no-op for root. Mounted URLs are stripped exactly once
// independently of Forwarded headers, which are not consulted.
func (p Prefix) Handler(next http.Handler) http.Handler {
	if p == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.ToLower(r.URL.EscapedPath())
		if strings.Contains(raw, "%2f") || strings.Contains(raw, "%5c") ||
			strings.Contains(raw, "%2e") || strings.Contains(raw, "%25") ||
			strings.Contains(r.URL.Path, "\\") || strings.Contains(r.URL.Path, "//") ||
			(r.URL.Path != "/" && path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/")) {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == string(p) && r.URL.EscapedPath() == string(p) {
			target := p.URL("/")
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, p.URL("/")) || !strings.HasPrefix(r.URL.EscapedPath(), p.URL("/")) {
			http.NotFound(w, r)
			return
		}
		http.StripPrefix(string(p), next).ServeHTTP(w, WithPrefix(r, p))
	})
}

func (p Prefix) Cookie(rootName, value string, age int) *http.Cookie {
	name, cookiePath := rootName, "/"
	if p != "" {
		sum := sha256.Sum256([]byte(p))
		name = "__Secure-" + strings.TrimPrefix(rootName, "__Host-") + "-" + hex.EncodeToString(sum[:8])
		cookiePath = p.URL("/")
	}
	return &http.Cookie{Name: name, Value: value, Path: cookiePath, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age}
}
