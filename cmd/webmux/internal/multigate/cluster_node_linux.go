//go:build linux

package multigate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"sync"
	"time"
)

// ClusterIdentity carries the coordinator-authenticated user identity assigned
// per node and login session.
type ClusterIdentity struct {
	Handle   string
	Subject  string
	Username string
}

// A mutually authenticated coordinator assigns an independent handle per node and login.
type clusterIdentity = ClusterIdentity

const identityHeader = "X-Webmux-Identity"

func (g *Gateway) clusterSession(r *http.Request, source netip.Addr) *clientSession {
	if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.Header.Values(identityHeader)) != 1 {
		return nil
	}
	raw, e := base64.RawURLEncoding.DecodeString(r.Header.Get(identityHeader))
	r.Header.Del(identityHeader)
	var id ClusterIdentity
	if e != nil || json.Unmarshal(raw, &id) != nil {
		return nil
	}
	return g.clusterTunnelSession(r.Context(), id, source)
}

func (g *Gateway) clusterTunnelSession(ctx context.Context, id ClusterIdentity, source netip.Addr) *clientSession {
	if g == nil || g.opt.ClusterResolver == nil || g.opt.Launcher == nil {
		return nil
	}
	if len(id.Handle) != 43 || id.Subject == "" || !validUser(id.Username) || !source.IsValid() {
		return nil
	}
	source = source.Unmap()
	key := "cluster:" + id.Handle + ":" + id.Subject + ":" + id.Username
	g.mu.Lock()
	s := g.sessions[key]
	g.mu.Unlock()
	if s != nil {
		if s.endpoint != g || s.ctx.Err() != nil {
			return nil
		}
		return s
	}
	u, e := g.opt.ClusterResolver.ResolveVerified(ctx, g.opt.ClusterIssuer, id.Subject, id.Username)
	if e != nil || u.UID < g.opt.MinUID || !validUser(u.Name) {
		return nil
	}
	v, e := g.opt.Launcher.Call(ctx, LaunchRequest{Op: "login", Mode: "oidc", Username: u.Name, ExpectedUID: u.UID, ExpectedGID: u.GID, RemoteAddr: source.String()})
	got, ok := g.replyUser(v)
	if e != nil || !ok || got != u || !g.storeSession(key, u, v.Generation, time.Now()) {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sessions[key]
}

// ServeClusterTunnel serves HTTP and WebSocket workspace traffic over one
// coordinator-authenticated outbound tunnel connection without requiring a
// listening TCP port or inbound TLS on the node.
func (g *Gateway) ServeClusterTunnel(ctx context.Context, conn net.Conn, id ClusterIdentity, source netip.Addr) error {
	if g == nil || conn == nil || ctx == nil {
		return errors.New("invalid cluster tunnel arguments")
	}
	if len(id.Handle) != 43 || id.Subject == "" || !validUser(id.Username) || !source.IsValid() {
		return errors.New("invalid cluster tunnel identity")
	}
	source = source.Unmap()
	s := g.clusterTunnelSession(ctx, id, source)
	if s == nil {
		return errors.New("cluster account unavailable")
	}

	tunnelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopSession := context.AfterFunc(s.ctx, cancel)
	defer stopSession()

	ln := newSingleConnListener(conn)
	defer func() {
		_ = ln.Close()
		_ = ln.closeConn()
	}()

	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			g.serveClusterTunnelHTTP(w, r, s, source)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    64 << 10,
		BaseContext:       func(net.Listener) context.Context { return tunnelCtx },
	}
	stopSrv := context.AfterFunc(tunnelCtx, func() {
		_ = ln.Close()
		_ = srv.Close()
		_ = ln.closeConn()
	})
	defer stopSrv()

	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		if tunnelCtx.Err() != nil {
			return tunnelCtx.Err()
		}
		return nil
	}
	return err
}

func (g *Gateway) serveClusterTunnelHTTP(w http.ResponseWriter, r *http.Request, s *clientSession, source netip.Addr) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodConnect || r.Method == http.MethodTrace {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Header.Get("Service-Worker") != "" || r.URL.Path == "/sw.js" {
		http.NotFound(w, r)
		return
	}
	if r.URL.RawPath != "" || strings.Contains(r.URL.Path, "\\") ||
		path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/api/auth/status" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"state":                  "disabled",
			"multiUser":              true,
			"rpIdValid":              false,
			"hasPasskeyForRpId":      false,
			"passkeyCount":           0,
			"sessionCount":           1,
			"recoveryCodesRemaining": 0,
		})
		return
	}
	if r.URL.Path == mount || strings.HasPrefix(r.URL.Path, mount+"/") ||
		r.URL.Path == "/local" || strings.HasPrefix(r.URL.Path, "/local/") ||
		r.URL.Path == "/api/auth" || strings.HasPrefix(r.URL.Path, "/api/auth/") {
		http.NotFound(w, r)
		return
	}
	if !g.opt.Permitted(r) {
		http.NotFound(w, r)
		return
	}
	g.proxy(w, r, s, source)
}

type singleConnListener struct {
	mu      sync.Mutex
	conn    *trackedClusterConn
	used    bool
	done    chan struct{}
	once    sync.Once
	netAddr net.Addr
}

func newSingleConnListener(conn net.Conn) *singleConnListener {
	ln := &singleConnListener{
		done:    make(chan struct{}),
		netAddr: &net.UnixAddr{Name: "webmux-cluster-tunnel", Net: "unix"},
	}
	ln.conn = &trackedClusterConn{Conn: conn, onClose: func() { _ = ln.Close() }}
	return ln
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if !l.used {
		l.used = true
		c := l.conn
		l.mu.Unlock()
		select {
		case <-l.done:
			_ = c.Close()
			return nil, net.ErrClosed
		default:
			return c, nil
		}
	}
	l.mu.Unlock()
	<-l.done
	return nil, net.ErrClosed
}

func (l *singleConnListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *singleConnListener) closeConn() error {
	return l.conn.Close()
}

func (l *singleConnListener) Addr() net.Addr { return l.netAddr }

type trackedClusterConn struct {
	net.Conn
	once    sync.Once
	onClose func()
}

func (c *trackedClusterConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.Conn.Close()
		if c.onClose != nil {
			c.onClose()
		}
	})
	return err
}
