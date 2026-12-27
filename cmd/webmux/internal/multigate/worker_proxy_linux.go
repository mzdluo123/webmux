//go:build linux

package multigate

import (
	"bufio"
	"context"
	"errors"
	"github.com/rainchan/webmux/internal/webbase"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"time"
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
	if r.Method == http.MethodPost && (r.URL.Path == "/api/uploads" || strings.HasSuffix(r.URL.Path, "/upload")) {
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(5 * time.Minute))
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	}
	headerTimeout := 10 * time.Second
	if strings.HasSuffix(r.URL.Path, "/code/archive") {
		headerTimeout = 5 * time.Minute
	}
	tr := &http.Transport{DialContext: func(c context.Context, _, _ string) (net.Conn, error) { return g.opt.WorkerDial(c, v.WorkerSocket) }, DisableKeepAlives: true, ResponseHeaderTimeout: headerTimeout}
	defer tr.CloseIdleConnections()
	p := httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(q *httputil.ProxyRequest) {
			q.SetURL(&url.URL{Scheme: "http", Host: g.workerOrigin.Host})
			proto := false
			for _, line := range q.Out.Header.Values("Sec-WebSocket-Protocol") {
				for _, value := range strings.Split(line, ",") {
					if strings.TrimSpace(value) == "webmux" {
						proto = true
					}
				}
			}
			for k := range q.Out.Header {
				low := strings.ToLower(k)
				if low == "cookie" || low == "authorization" || low == "sec-websocket-protocol" || strings.HasPrefix(low, "x-webmux-") || strings.HasPrefix(low, "x-forwarded-") || strings.HasPrefix(low, "x-auth-") {
					q.Out.Header.Del(k)
				}
			}
			if g.base != "" {
				q.Out.Header.Set(webbase.WorkerHeader, string(g.base))
			}
			if proto {
				q.Out.Header.Set("Sec-WebSocket-Protocol", "webmux")
			}
		},
		ModifyResponse: func(res *http.Response) error {
			if g.opt.FrontendVersion != nil {
				g.opt.FrontendVersion(res.Header)
			}
			res.Header.Del("Set-Cookie")
			res.Header.Del("Clear-Site-Data")
			res.Header.Del("Service-Worker-Allowed")
			for name := range res.Header {
				if strings.HasPrefix(strings.ToLower(name), "x-accel-") {
					res.Header.Del(name)
				}
			}
			res.Header.Set("Cache-Control", "no-store")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "worker unavailable", http.StatusServiceUnavailable)
		},
	}
	p.ServeHTTP(wh, r.WithContext(ctx))
}
