package winnode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/webbase"
)

const (
	sessionTTL          = 12 * time.Hour
	maxUnlockedSessions = 1024
	loginRateWindow     = time.Minute
	loginRateLimit      = 12
	maxLoginBodyBytes   = 4096
	maxActivePerSession = 32
	maxActivePerSID     = 64
)

// WinUserInfo identifies an authenticated Windows local or domain account.
type WinUserInfo struct {
	SID, Domain, Username string
}

// DisplayName formats the Windows account as DOMAIN\Username (or Username).
func (u WinUserInfo) DisplayName() string {
	if u.Domain != "" && u.Domain != "." {
		return u.Domain + `\` + u.Username
	}
	return u.Username
}

// WinWorkerHandle describes a running per-user worker process and its AF_UNIX endpoint.
type WinWorkerHandle struct {
	User                   WinUserInfo
	SocketPath, Generation string
}

// WinLauncher authenticates Windows credentials and manages per-user worker processes.
type WinLauncher interface {
	AuthenticateAndEnsureWorker(ctx context.Context, domain, username, password []byte) (WinWorkerHandle, error)
	VerifyWorker(ctx context.Context, sid, generation string) (WinWorkerHandle, bool)
	StopWorker(ctx context.Context, sid string) error
	Shutdown(ctx context.Context) error
}

// TunnelIdentity carries coordinator-authenticated OIDC identity for one browser session.
type TunnelIdentity struct {
	Handle, Subject, Username string
}

type sessionKey struct{ handle, subject string }

type unlockedSession struct {
	handle    WinWorkerHandle
	expiresAt time.Time
	ctx       context.Context
	cancel    context.CancelFunc
	active    int
	conns     map[net.Conn]struct{}
}

// SessionManager maps coordinator OIDC (handle, subject) sessions to unlocked
// Windows per-user workers and proxies authorized HTTP/WebSocket traffic.
type SessionManager struct {
	launcher     WinLauncher
	workerOrigin *url.URL
	WorkerDial   func(context.Context, string) (net.Conn, error)
	Now          func() time.Time

	mu       sync.Mutex
	sessions map[sessionKey]*unlockedSession
	active   map[string]int
	attempts map[netip.Addr][]time.Time
}

// NewSessionManager creates a cross-platform Windows multi-user session manager.
func NewSessionManager(launcher WinLauncher, workerOrigin *url.URL) (*SessionManager, error) {
	if launcher == nil || workerOrigin == nil || workerOrigin.Scheme != "https" || workerOrigin.Host == "" {
		return nil, errors.New("windows launcher and valid HTTPS worker origin are required")
	}
	originCopy := *workerOrigin
	return &SessionManager{
		launcher:     launcher,
		workerOrigin: &originCopy,
		WorkerDial: func(ctx context.Context, sock string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", sock)
		},
		Now:      time.Now,
		sessions: make(map[sessionKey]*unlockedSession),
		active:   make(map[string]int),
		attempts: make(map[netip.Addr][]time.Time),
	}, nil
}

// Close cancels all unlocked browser sessions and closes their active proxied connections.
func (m *SessionManager) Close() {
	m.mu.Lock()
	entries := m.sessions
	m.sessions = make(map[sessionKey]*unlockedSession)
	m.mu.Unlock()
	for _, s := range entries {
		m.terminateSession(s)
	}
}

func (m *SessionManager) terminateSession(s *unlockedSession) {
	if s == nil {
		return
	}
	s.cancel()
	m.mu.Lock()
	conns := s.conns
	s.conns = nil
	m.mu.Unlock()
	for c := range conns {
		_ = c.Close()
	}
}

// ServeTunnel serves HTTP and WebSocket traffic over one coordinator-authenticated
// outbound tunnel connection for a single OIDC browser identity.
func (m *SessionManager) ServeTunnel(ctx context.Context, conn net.Conn, id TunnelIdentity, source netip.Addr) error {
	if m == nil || conn == nil || ctx == nil || len(id.Handle) != 43 || id.Subject == "" || id.Username == "" || !source.IsValid() {
		return errors.New("invalid tunnel arguments or identity")
	}
	source = source.Unmap()
	tunnelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ln := newSingleConnListener(conn)
	defer func() { _ = ln.Close(); _ = conn.Close() }()

	srv := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { m.serveHTTP(w, r, id, source) }),
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    64 << 10,
		BaseContext:       func(net.Listener) context.Context { return tunnelCtx },
	}
	defer context.AfterFunc(tunnelCtx, func() { _ = ln.Close(); _ = srv.Close(); _ = conn.Close() })()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return tunnelCtx.Err()
}

func (m *SessionManager) serveHTTP(w http.ResponseWriter, r *http.Request, id TunnelIdentity, source netip.Addr) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodConnect || r.Method == http.MethodTrace {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Header.Get("Service-Worker") != "" || r.URL.Path == "/sw.js" || r.URL.RawPath != "" ||
		strings.Contains(r.URL.Path, "\\") || (path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/") {
		http.NotFound(w, r)
		return
	}
	switch r.URL.Path {
	case "/__webmux/win-auth/status":
		if requireMethod(w, r, http.MethodGet) {
			sess, verified := m.lookupUnlocked(r.Context(), id)
			winUser := ""
			if sess != nil {
				winUser = verified.User.DisplayName()
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"required": true, "unlocked": sess != nil,
				"sub": id.Subject, "oidc_username": id.Username, "windows_user": winUser,
			})
		}
		return
	case "/__webmux/win-auth/login":
		if requireMethod(w, r, http.MethodPost) {
			m.handleLogin(w, r, id, source)
		}
		return
	case "/__webmux/win-auth/logout":
		if requireMethod(w, r, http.MethodPost) {
			key := sessionKey{id.Handle, id.Subject}
			m.mu.Lock()
			sess := m.sessions[key]
			delete(m.sessions, key)
			m.mu.Unlock()
			m.terminateSession(sess)
			w.WriteHeader(http.StatusNoContent)
		}
		return
	case "/api/auth/status":
		if requireMethod(w, r, http.MethodGet) {
			if sess, _ := m.lookupUnlocked(r.Context(), id); sess == nil {
				writeErrJSON(w, http.StatusPreconditionRequired, "windows_credentials_required")
			} else {
				writeJSON(w, http.StatusOK, map[string]any{
					"state": "disabled", "multiUser": true, "rpIdValid": false,
					"hasPasskeyForRpId": false, "passkeyCount": 0, "sessionCount": 1, "recoveryCodesRemaining": 0,
				})
			}
		}
		return
	}
	if hasPathPrefix(r.URL.Path, "/local") || hasPathPrefix(r.URL.Path, "/api/auth") || hasPathPrefix(r.URL.Path, "/__webmux") {
		http.NotFound(w, r)
		return
	}
	sess, verified := m.lookupUnlocked(r.Context(), id)
	if sess == nil {
		writeErrJSON(w, http.StatusPreconditionRequired, "windows_credentials_required")
		return
	}
	m.proxy(w, r, sess, verified)
}

func (m *SessionManager) handleLogin(w http.ResponseWriter, r *http.Request, id TunnelIdentity, source netip.Addr) {
	if !m.allowLoginAttempt(source) {
		writeErrJSON(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxLoginBodyBytes+1))
	defer clear(rawBody)
	var req struct {
		Domain   string `json:"domain"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(bytes.NewReader(rawBody))
	dec.DisallowUnknownFields()
	var trailing any
	if err != nil || len(rawBody) == 0 || len(rawBody) > maxLoginBodyBytes ||
		dec.Decode(&req) != nil || !errors.Is(dec.Decode(&trailing), io.EOF) ||
		strings.TrimSpace(req.Username) == "" || req.Password == "" {
		writeErrJSON(w, http.StatusBadRequest, "invalid_request")
		return
	}
	domainBytes, userBytes, passBytes := []byte(req.Domain), []byte(req.Username), []byte(req.Password)
	defer func() { clear(domainBytes); clear(userBytes); clear(passBytes) }()

	handle, err := m.launcher.AuthenticateAndEnsureWorker(r.Context(), domainBytes, userBytes, passBytes)
	if err != nil {
		writeErrJSON(w, http.StatusUnauthorized, "invalid_credentials")
		return
	}
	m.storeUnlocked(id, handle)
	writeJSON(w, http.StatusOK, map[string]any{"unlocked": true, "windows_user": handle.User.DisplayName()})
}

func (m *SessionManager) allowLoginAttempt(source netip.Addr) bool {
	now := m.Now()
	cutoff := now.Add(-loginRateWindow)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.attempts) > 4096 {
		for ip, ts := range m.attempts {
			if len(ts) == 0 || !ts[len(ts)-1].After(cutoff) {
				delete(m.attempts, ip)
			}
		}
	}
	kept := slices.DeleteFunc(m.attempts[source], func(t time.Time) bool { return !t.After(cutoff) })
	if len(kept) >= loginRateLimit {
		m.attempts[source] = kept
		return false
	}
	m.attempts[source] = append(kept, now)
	return true
}

func (m *SessionManager) storeUnlocked(id TunnelIdentity, handle WinWorkerHandle) {
	now := m.Now()
	key := sessionKey{id.Handle, id.Subject}
	ctx, cancel := context.WithCancel(context.Background())
	entry := &unlockedSession{handle: handle, expiresAt: now.Add(sessionTTL), ctx: ctx, cancel: cancel, conns: make(map[net.Conn]struct{})}
	m.mu.Lock()
	prev := m.sessions[key]
	if len(m.sessions) >= maxUnlockedSessions && prev == nil {
		var oldestKey sessionKey
		var oldest *unlockedSession
		for k, s := range m.sessions {
			if !now.Before(s.expiresAt) {
				delete(m.sessions, k)
				go m.terminateSession(s)
			} else if oldest == nil || s.expiresAt.Before(oldest.expiresAt) {
				oldestKey, oldest = k, s
			}
		}
		if len(m.sessions) >= maxUnlockedSessions && oldest != nil {
			delete(m.sessions, oldestKey)
			go m.terminateSession(oldest)
		}
	}
	m.sessions[key] = entry
	m.mu.Unlock()
	m.terminateSession(prev)
}

func (m *SessionManager) lookupUnlocked(ctx context.Context, id TunnelIdentity) (*unlockedSession, WinWorkerHandle) {
	key := sessionKey{id.Handle, id.Subject}
	now := m.Now()
	m.mu.Lock()
	sess := m.sessions[key]
	if sess == nil || !now.Before(sess.expiresAt) || sess.ctx.Err() != nil {
		delete(m.sessions, key)
		m.mu.Unlock()
		m.terminateSession(sess)
		return nil, WinWorkerHandle{}
	}
	handle := sess.handle
	m.mu.Unlock()
	if verified, ok := m.launcher.VerifyWorker(ctx, handle.User.SID, handle.Generation); ok &&
		verified.User.SID == handle.User.SID && verified.Generation == handle.Generation {
		return sess, verified
	}
	m.mu.Lock()
	if m.sessions[key] == sess {
		delete(m.sessions, key)
	}
	m.mu.Unlock()
	m.terminateSession(sess)
	return nil, WinWorkerHandle{}
}

func (m *SessionManager) proxy(w http.ResponseWriter, r *http.Request, sess *unlockedSession, verified WinWorkerHandle) {
	sid := verified.User.SID
	m.mu.Lock()
	if sess.ctx.Err() != nil || m.active[sid] >= maxActivePerSID || sess.active >= maxActivePerSession {
		m.mu.Unlock()
		http.Error(w, "session temporarily unavailable", http.StatusTooManyRequests)
		return
	}
	sess.active++
	m.active[sid]++
	m.mu.Unlock()
	wh := &hijackTracker{ResponseWriter: w, m: m, s: sess}
	defer func() {
		m.mu.Lock()
		sess.active--
		if m.active[sid]--; m.active[sid] == 0 {
			delete(m.active, sid)
		}
		if wh.conn != nil {
			delete(sess.conns, wh.conn)
		}
		m.mu.Unlock()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(sess.ctx, cancel)()

	headerTimeout := 10 * time.Second
	if strings.HasSuffix(r.URL.Path, "/code/archive") {
		headerTimeout = 5 * time.Minute
	}
	tr := &http.Transport{
		DialContext:           func(c context.Context, _, _ string) (net.Conn, error) { return m.WorkerDial(c, verified.SocketPath) },
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: headerTimeout,
	}
	defer tr.CloseIdleConnections()
	(&httputil.ReverseProxy{
		Transport:      tr,
		Rewrite:        m.rewriteProxyRequest,
		ModifyResponse: sanitizeWorkerResponse,
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(rw, "worker unavailable", http.StatusServiceUnavailable)
		},
	}).ServeHTTP(wh, r.WithContext(ctx))
}

func (m *SessionManager) rewriteProxyRequest(q *httputil.ProxyRequest) {
	q.SetURL(&url.URL{Scheme: "http", Host: m.workerOrigin.Host})
	proto := false
	for _, line := range q.Out.Header.Values("Sec-WebSocket-Protocol") {
		for value := range strings.SplitSeq(line, ",") {
			if strings.TrimSpace(value) == "webmux" {
				proto = true
			}
		}
	}
	var workerBase string
	if rawBase := q.Out.Header.Values(webbase.WorkerHeader); len(rawBase) == 1 {
		if parsed, err := webbase.Parse(rawBase[0]); err == nil && string(parsed) == rawBase[0] {
			workerBase = rawBase[0]
		}
	}
	for k := range q.Out.Header {
		low := strings.ToLower(k)
		if low == "cookie" || low == "authorization" || low == "sec-websocket-protocol" ||
			strings.HasPrefix(low, "x-webmux-") || strings.HasPrefix(low, "x-forwarded-") || strings.HasPrefix(low, "x-auth-") {
			q.Out.Header.Del(k)
		}
	}
	if len(q.Out.Header.Values("Origin")) > 0 {
		q.Out.Header.Set("Origin", m.workerOrigin.String())
	}
	if workerBase != "" {
		q.Out.Header.Set(webbase.WorkerHeader, workerBase)
	}
	if proto {
		q.Out.Header.Set("Sec-WebSocket-Protocol", "webmux")
	}
}

func sanitizeWorkerResponse(res *http.Response) error {
	for _, h := range []string{"Set-Cookie", "Clear-Site-Data", "Service-Worker-Allowed"} {
		res.Header.Del(h)
	}
	for name := range res.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-accel-") {
			res.Header.Del(name)
		}
	}
	res.Header.Set("Cache-Control", "no-store")
	return nil
}

type hijackTracker struct {
	http.ResponseWriter
	m    *SessionManager
	s    *unlockedSession
	conn net.Conn
}

func (w *hijackTracker) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *hijackTracker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	if w.s.ctx.Err() != nil {
		return nil, nil, errors.New("session expired")
	}
	c, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.s.conns[c] = struct{}{}
		w.conn = c
	}
	return c, rw, err
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func hasPathPrefix(p, prefix string) bool { return p == prefix || strings.HasPrefix(p, prefix+"/") }
func writeErrJSON(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type singleConnListener struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newSingleConnListener(conn net.Conn) *singleConnListener {
	ln := &singleConnListener{ch: make(chan net.Conn, 1), done: make(chan struct{})}
	ln.ch <- &trackedConn{Conn: conn, onClose: func() { _ = ln.Close() }}
	return ln
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case c := <-l.ch:
		return c, nil
	}
}
func (l *singleConnListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *singleConnListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

type trackedConn struct {
	net.Conn
	onClose func()
}

func (c *trackedConn) Close() error { c.onClose(); return c.Conn.Close() }
