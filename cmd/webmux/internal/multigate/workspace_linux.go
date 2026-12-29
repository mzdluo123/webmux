//go:build linux

package multigate

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

// serveWorkspace authorizes the entire worker separately from terminal grants.
func (f *FleetCoordinator) serveWorkspace(w http.ResponseWriter, r *http.Request, frontend http.Handler) {
	w.Header().Set("Cache-Control", "private, no-store")
	c := f.sessions
	node, _, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, c.base.URL("/nodes/")), "/")
	base, err := webbase.Parse(c.base.URL("/nodes/" + node))
	if !ok || err != nil || !fleetBrowserNode.MatchString(node) {
		http.NotFound(w, r)
		return
	}
	id, s := c.session(r)
	rule := f.workspaceRules[fleetEnrollmentKey{s.actor.issuer, s.actor.subject, node, ""}]
	if !rule.Workspace || s.lifetime == nil || s.lifetime.Err() != nil || !multiregistry.ValidSourceIP(s.sourceIP) || requestClientAddr(r, c.trustedProxies) != s.sourceIP {
		http.NotFound(w, r)
		return
	}
	base.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/auth/status" {
			if len(r.Header.Values("Origin")) > 0 && !c.sameOrigin(r) {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
			serveDisabledAuthStatus(w)
			return
		}
		if !TerminalRoutes(r) {
			http.NotFound(w, r)
			return
		}
		ws := strings.HasPrefix(r.URL.Path, "/ws/")
		if (ws || r.Method != http.MethodGet && r.Method != http.MethodHead || len(r.Header.Values("Origin")) > 0) && !c.sameOrigin(r) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		if !ws && !strings.HasPrefix(r.URL.Path, "/api/") {
			frontend.ServeHTTP(w, webbase.WithPrefix(r, base))
			return
		}
		if ws || r.Method != http.MethodGet && r.Method != http.MethodHead {
			slog.Info("fleet workspace request", "issuer", s.actor.issuer, "subject", s.actor.subject, "node", node, "method", r.Method, "route", r.URL.Path)
		}
		access := multiregistry.ExistingAccess{Session: id, Lifetime: s.lifetime, SourceIP: s.sourceIP, Binding: multiregistry.TerminalBinding{
			Worker: node, Principal: rule.Grant}}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(s.lifetime, cancel)
		defer stop()
		proxyWorker(w, r.WithContext(ctx), f.host, base, nil, func(context.Context) (net.Conn, error) {
			data, err := f.native.OpenWorkspace(ctx, access)
			if err != nil {
				return nil, err
			}
			return websocket.NetConn(ctx, data.WS, websocket.MessageBinary), nil
		})
	})).ServeHTTP(w, r)
}
