//go:build linux

package multigate

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/rainchan/webmux/internal/webbase"
)

type wrapped struct {
	http.ResponseWriter
	g    *Gateway
	s    *clientSession
	conn net.Conn
}

func (w *wrapped) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *wrapped) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.g.mu.Lock()
	defer w.g.mu.Unlock()
	if w.s.ctx.Err() != nil {
		return nil, nil, errors.New("login expired")
	}
	c, r, e := http.NewResponseController(w.ResponseWriter).Hijack()
	if e == nil {
		w.s.conns[c] = struct{}{}
		w.conn = c
	}
	return c, r, e
}
func (g *Gateway) proxy(w http.ResponseWriter, r *http.Request, s *clientSession, source netip.Addr) {
	g.mu.Lock()
	if s.ctx.Err() != nil || g.active[s.user.UID] >= 64 || s.active >= 32 {
		g.mu.Unlock()
		http.Error(w, "session temporarily unavailable", http.StatusTooManyRequests)
		return
	}
	s.active++
	g.active[s.user.UID]++
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		s.active--
		g.active[s.user.UID]--
		if g.active[s.user.UID] == 0 {
			delete(g.active, s.user.UID)
		}
	}()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	done := context.AfterFunc(s.ctx, cancel)
	defer done()
	if s.ctx.Err() != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	// Confirm canonical login identity and current worker each time before routing.
	v, e := g.verifyWorker(ctx, s, source)
	u, ok := g.replyUser(v)
	if e != nil || !ok || u != s.user || v.Generation != s.generation || s.ctx.Err() != nil {
		http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		return
	}
	// Keep the UI current while existing workers retain their PTYs.
	if g.opt.Frontend != nil && !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/ws/") && TerminalRoutes(r) {
		g.opt.Frontend.ServeHTTP(w, webbase.WithPrefix(r, g.base))
		return
	}
	// The launcher pins one internal origin. Translate only the origin
	// verified for this mount and retain its public base path.
	if len(r.Header.Values("Origin")) != 0 {
		if !g.passOrigin(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r = r.Clone(r.Context())
		r.Header.Set("Origin", g.workerOrigin.String())
	}
	wh := &wrapped{ResponseWriter: w, g: g, s: s}
	defer func() { g.mu.Lock(); delete(s.conns, wh.conn); g.mu.Unlock() }()
	proxyWorker(wh, r.WithContext(ctx), g.workerOrigin.Host, g.base, g.opt.FrontendVersion, func(c context.Context) (net.Conn, error) { return g.opt.WorkerDial(c, v.WorkerSocket) })
}
