//go:build linux || windows

package multigate

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

func (c *clusterSite) serveNodeWorkspace(w http.ResponseWriter, r *http.Request, s *clusterLogin, node *clusterNode, base webbase.Prefix, slug, tail string, ws bool) {
	nodeBase, err := webbase.Parse(base.URL("/" + slug))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	subReq := r.Clone(r.Context())
	subReq.URL.Path = "/" + tail
	subReq.URL.RawPath = ""
	p := subReq.URL.Path
	isWinMulti := node.platform == "windows" && node.mode == clusterModeMultiUser
	isLinuxPAM := c.isLinuxPAMClusterNode(node)
	proxyToNode := func() {
		if c.fleet == nil {
			http.Error(w, "Unavailable", http.StatusServiceUnavailable)
			return
		}
		sourceIP := clusterClientAddr(r, c.trustedProxies)
		if !multiregistry.ValidSourceIP(sourceIP) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.mu.Lock()
		if s.handles == nil {
			s.handles = make(map[string]string)
		}
		handle := s.handles[slug]
		if handle == "" {
			handle, err = newOpaque()
			if err == nil {
				s.handles[slug] = handle
			}
		}
		s.mu.Unlock()
		if err != nil {
			http.Error(w, "Unavailable", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go c.watch(ctx, cancel, s, slug, 10*time.Second)
		node.active.Add(1)
		defer node.active.Add(-1)
		access := multiregistry.ExistingAccess{
			Session:  handle,
			Lifetime: ctx,
			SourceIP: sourceIP,
			Binding: multiregistry.TerminalBinding{
				Worker:    slug,
				Principal: node.grant,
			},
			Identity: &multiregistry.DataIdentity{
				Handle:   handle,
				Subject:  s.actor.subject,
				Username: s.actor.username,
			},
		}
		dial := func(context.Context) (net.Conn, error) {
			data, openErr := c.fleet.OpenWorkspace(ctx, access)
			if openErr != nil {
				return nil, openErr
			}
			return websocket.NetConn(ctx, data.WS, websocket.MessageBinary), nil
		}
		outWriter := w
		var tracker *winUnlockStatusWriter
		var linuxTracker *linuxPAMStatusWriter
		if isWinMulti && !ws {
			tracker = newWinUnlockStatusWriter(w, p)
			outWriter = tracker
		} else if isLinuxPAM && !ws {
			linuxTracker = &linuxPAMStatusWriter{ResponseWriter: w}
			outWriter = linuxTracker
		}
		proxyWorker(outWriter, subReq.WithContext(ctx), c.workerHost, nodeBase, c.cfg.FrontendVersion, dial)
		if tracker != nil {
			if unlocked, changed := tracker.UnlockedTransition(p, r.Method); changed {
				s.mu.Lock()
				if s.winUnlocked == nil {
					s.winUnlocked = make(map[string]bool)
				}
				s.winUnlocked[slug] = unlocked
				s.mu.Unlock()
			}
		} else if linuxTracker != nil {
			if unlocked, changed := linuxTracker.UnlockedTransition(p, r.Method); changed {
				s.mu.Lock()
				if s.linuxUnlocked == nil {
					s.linuxUnlocked = make(map[string]bool)
				}
				s.linuxUnlocked[slug] = unlocked
				s.mu.Unlock()
			}
		}
	}
	if isWinMulti {
		s.mu.Lock()
		unlocked := s.winUnlocked[slug]
		s.mu.Unlock()
		if serveClusterWindowsGate(w, r, p, true, unlocked, c.vault, c.vaultScope(), slug, s.actor.subject, proxyToNode) {
			return
		}
	}
	if isLinuxPAM {
		if isLinuxPAMClusterAuthRoute(p) {
			proxyToNode()
			return
		}
		s.mu.Lock()
		unlocked := s.linuxUnlocked[slug]
		s.mu.Unlock()
		if !unlocked && (r.Method == http.MethodGet || r.Method == http.MethodHead) && (p == "/" || p == "/index.html") {
			http.Redirect(w, r, nodeBase.URL(mount+"/login"), http.StatusSeeOther)
			return
		}
	}
	if p == "/local" || strings.HasPrefix(p, "/local/") || p == "/api/auth" || strings.HasPrefix(p, "/api/auth/") || !TerminalRoutes(subReq) {
		http.NotFound(w, r)
		return
	}
	if !ws && !strings.HasPrefix(p, "/api/") && c.cfg.Frontend != nil {
		c.cfg.Frontend.ServeHTTP(w, webbase.WithPrefix(subReq, nodeBase))
		return
	}
	proxyToNode()
}
