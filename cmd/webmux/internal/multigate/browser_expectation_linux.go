//go:build linux

package multigate

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/rainchan/webmux/internal/webbase"
)

const expectedBrowserQuery = "__webmux_expected"

func needsBrowserExpectation(r *http.Request, upgraded bool) bool {
	p := r.URL.Path
	return upgraded || r.Method != http.MethodGet && r.Method != http.MethodHead ||
		p == "/api" || strings.HasPrefix(p, "/api/") ||
		p == "/ws" || strings.HasPrefix(p, "/ws/")
}

// The label can only narrow the already verified cookie's authority. Keep it
// out of forwarded URLs and never interpret it as a credential or account ID.
func requireBrowserExpectation(r *http.Request, current string) (*http.Request, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	marker := q[expectedBrowserQuery]
	if err != nil || !webbase.ValidBrowserScope(current) || len(marker) != 1 ||
		subtle.ConstantTimeCompare([]byte(marker[0]), []byte(current)) != 1 {
		return r, false
	}
	q.Del(expectedBrowserQuery)
	next := r.Clone(r.Context())
	next.URL.RawQuery = q.Encode()
	return next, true
}
