//go:build linux

package multigate

import (
	"net/http"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

// BrowserPage guards an independently supplied coordinator-only shell. It
// receives an already validated/prefix-stripped request. It never supplies an
// alternate identity or chooses a terminal. OIDC navigation need not send Origin;
// opaque cookie, canonical Host, TLS and the same immutable source IP still must
// match. The protected streaming/attachment routes separately require Origin.
func (f *FleetCoordinator) BrowserPage(shell http.Handler) http.Handler {
	return f.browserPage(shell, nil)
}

func (f *FleetCoordinator) browserPage(shell, login http.Handler) http.Handler {
	if f == nil || f.sessions == nil || shell == nil {
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Host != f.host || r.URL.Path != "/" ||
			r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		_, session := f.sessions.session(r)
		if session.lifetime == nil || session.lifetime.Err() != nil ||
			!multiregistry.ValidSourceIP(session.sourceIP) ||
			requestClientAddr(r, f.sessions.trustedProxies) != session.sourceIP {
			if login != nil {
				login.ServeHTTP(w, r)
				return
			}
			http.Error(w, "sign in required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		shell.ServeHTTP(w, r)
	})
}
