//go:build linux

// Package multigate implements the opt-in, unprivileged WebMux gateway.
package multigate

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const mount = "/__webmux"
const cookieName = "__Host-webmux-multi"
const maxSessions = 4096

type User struct {
	UID  uint32
	GID  uint32
	Name string
}
type LaunchRequest struct {
	Version     int    `json:"v"`
	Op          string `json:"op"`
	Mode        string `json:"mode,omitempty"`
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"`
	RemoteAddr  string `json:"remote_addr,omitempty"`
	UID         uint32 `json:"uid,omitempty"`
	Generation  string `json:"generation,omitempty"`
	ExpectedUID uint32 `json:"expected_uid,omitempty"`
	ExpectedGID uint32 `json:"expected_gid,omitempty"`
}
type LaunchReply struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	UID          uint32 `json:"uid,omitempty"`
	GID          uint32 `json:"gid,omitempty"`
	Username     string `json:"username,omitempty"`
	WorkerSocket string `json:"worker_socket,omitempty"`
	Generation   string `json:"generation,omitempty"`
}
type Launcher interface {
	Call(context.Context, LaunchRequest) (LaunchReply, error)
}
type LocalLauncher struct{ Socket string }

var errIPC = errors.New("launcher unavailable")

func unixDial(ctx context.Context, socket string, peerUID uint32) (net.Conn, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, errIPC
	}
	uc, ok := c.(*net.UnixConn)
	if !ok {
		c.Close()
		return nil, errIPC
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		c.Close()
		return nil, errIPC
	}
	var cred *syscall.Ucred
	var ctlErr error
	err = raw.Control(func(fd uintptr) {
		cred, ctlErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err != nil || ctlErr != nil || cred == nil || cred.Uid != peerUID {
		c.Close()
		return nil, errIPC
	}
	return c, nil
}

func (l LocalLauncher) Call(ctx context.Context, q LaunchRequest) (LaunchReply, error) {
	var v LaunchReply
	c, err := unixDial(ctx, l.Socket, 0)
	if err != nil {
		return v, err
	}
	defer c.Close()
	duration := 8 * time.Second
	if q.Op == "login" {
		duration = 40 * time.Second
	} else if q.Op == "stop" {
		duration = 15 * time.Second
	}
	end := time.Now().Add(duration)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(end) {
		end = deadline
	}
	if c.SetDeadline(end) != nil {
		return v, errIPC
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	q.Version = 1
	if json.NewEncoder(c).Encode(q) != nil {
		return v, errIPC
	}
	line, err := bufio.NewReader(io.LimitReader(c, 8193)).ReadBytes('\n')
	if err != nil || len(line) > 8192 || json.Unmarshal(line, &v) != nil {
		return LaunchReply{}, errIPC
	}
	return v, nil
}

// OIDC must be backed by the expected issuer configuration; its adapter owns PKCE, state,
// nonce, ID-token issuer/audience/expiry verification and claim-to-account binding.
type OIDC interface {
	Begin(http.ResponseWriter, *http.Request)
	Finish(http.ResponseWriter, *http.Request) (User, error)
}
type Options struct {
	Origin         string
	WorkerDir      string
	Launcher       Launcher
	OIDC           OIDC
	Password       bool
	MinUID         uint32
	TrustedProxies []netip.Prefix
	Permitted      func(*http.Request) bool
	// Tests can inject an unprivileged Unix fixture; production defaults to validating root binder.
	WorkerDial func(context.Context, string) (net.Conn, error)
}
type clientSession struct {
	user       User
	generation string
	expires    time.Time
	cancel     context.CancelFunc
	ctx        context.Context
	conns      map[net.Conn]struct{}
	active     int
}
type attempt struct {
	window time.Time
	n      int
}
type validationKey struct {
	uid        uint32
	generation string
}
type validation struct {
	ready  chan struct{}
	until  time.Time
	result LaunchReply
	err    error
}
type Gateway struct {
	opt        Options
	gateOrigin *url.URL
	mu         sync.Mutex
	sessions   map[string]*clientSession
	revoked    map[uint32]User
	active     map[uint32]int
	checks     map[validationKey]*validation
	limits     map[netip.Addr]attempt
	pam        chan struct{}
}

func New(o Options) (*Gateway, error) {
	u, e := url.Parse(o.Origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		o.Launcher == nil || o.Permitted == nil || (!o.Password && o.OIDC == nil) || !filepath.IsAbs(o.WorkerDir) || filepath.Clean(o.WorkerDir) != o.WorkerDir ||
		o.WorkerDir == "/" {
		return nil, errors.New("invalid multi-user gateway configuration")
	}
	if o.MinUID < 1 {
		o.MinUID = 1000
	}
	for _, p := range o.TrustedProxies {
		if !p.IsValid() || p.Bits() == 0 || p.Addr().Is4In6() {
			return nil, errors.New("invalid trusted proxy network")
		}
	}
	o.TrustedProxies = append([]netip.Prefix(nil), o.TrustedProxies...)
	if o.WorkerDial == nil {
		o.WorkerDial = func(ctx context.Context, p string) (net.Conn, error) { return unixDial(ctx, p, 0) }
	}
	return &Gateway{opt: o, gateOrigin: u, sessions: make(map[string]*clientSession), revoked: make(map[uint32]User),
		active: make(map[uint32]int), checks: make(map[validationKey]*validation), limits: make(map[netip.Addr]attempt), pam: make(chan struct{}, 16)}, nil
}
func validUser(s string) bool {
	if len(s) == 0 || len(s) > 128 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, c := range s {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("_.@-", c)) {
			return false
		}
	}
	return s != "root"
}
func (g *Gateway) replyUser(v LaunchReply) (User, bool) {
	u := User{v.UID, v.GID, v.Username}
	return u, v.OK && u.UID >= g.opt.MinUID && u.GID != 0 && validUser(u.Name) && validGeneration(v.Generation) && v.WorkerSocket == g.workerPath(u.UID, v.Generation)
}
func validGeneration(s string) bool {
	if len(s) != 32 || strings.ToLower(s) != s {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func (g *Gateway) workerPath(uid uint32, generation string) string {
	return filepath.Join(g.opt.WorkerDir, strconv.FormatUint(uint64(uid), 10)+"-"+generation+".sock")
}
func (g *Gateway) allow(ip netip.Addr, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if len(g.limits) >= 4096 {
		for k, v := range g.limits {
			if now.Sub(v.window) >= time.Minute {
				delete(g.limits, k)
			}
		}
	}
	a, ok := g.limits[ip]
	if !ok && len(g.limits) >= 4096 {
		return false
	}
	if !ok || now.Sub(a.window) >= time.Minute {
		a = attempt{window: now}
	}
	if a.n >= 12 {
		return false
	}
	a.n++
	g.limits[ip] = a
	return true
}
func validSessionCookie(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func erase(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}
func (g *Gateway) closeLocked(s *clientSession) {
	s.cancel()
	for c := range s.conns {
		c.Close()
	}
}
func (g *Gateway) createSession(w http.ResponseWriter, u User, generation string, now time.Time) bool {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		return false
	}
	t := hex.EncodeToString(b[:])
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, stop := g.revoked[u.UID]; stop {
		return false
	}
	count := 0
	for token, s := range g.sessions {
		if !s.expires.After(now) {
			g.closeLocked(s)
			delete(g.sessions, token)
			continue
		}
		if s.user.UID == u.UID {
			if s.user != u {
				return false
			}
			count++
		}
	}
	if len(g.sessions) >= maxSessions || count >= 16 {
		return false
	}
	expires := now.Add(12 * time.Hour)
	ctx, cancel := context.WithDeadline(context.Background(), expires)
	sess := &clientSession{u, generation, expires, cancel, ctx, make(map[net.Conn]struct{}), 0}
	g.sessions[t] = sess
	context.AfterFunc(ctx, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.sessions[t] == sess {
			g.closeLocked(sess)
			delete(g.sessions, t)
		}
	})
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: t, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 43200})
	return true
}
func (g *Gateway) session(r *http.Request) (string, *clientSession) {
	c, e := r.Cookie(cookieName)
	if e != nil || !validSessionCookie(c.Value) {
		return "", nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.sessions[c.Value]
	if s != nil && !s.expires.After(time.Now()) {
		g.closeLocked(s)
		delete(g.sessions, c.Value)
		return "", nil
	}
	return c.Value, s
}

// Revoke is intentionally not registered as an HTTP route. A local administrator
// calls it only with a verified identity. On failed stop, web access remains denied.
func (g *Gateway) Revoke(ctx context.Context, u User) error {
	if u.UID < g.opt.MinUID || !validUser(u.Name) {
		return errors.New("invalid revoke identity")
	}
	g.mu.Lock()
	g.revoked[u.UID] = u
	for k := range g.checks {
		if k.uid == u.UID {
			delete(g.checks, k)
		}
	}
	for t, s := range g.sessions {
		if s.user.UID == u.UID {
			g.closeLocked(s)
			delete(g.sessions, t)
		}
	}
	g.mu.Unlock()
	r, e := g.opt.Launcher.Call(ctx, LaunchRequest{Op: "stop", UID: u.UID, Username: u.Name})
	if e != nil || !r.OK {
		return errors.New("worker stop not confirmed")
	}
	return nil
}
func (g *Gateway) passOrigin(r *http.Request) bool {
	x := r.Header.Values("Origin")
	return len(x) == 1 && x[0] == g.opt.Origin
}
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !strings.EqualFold(r.Host, g.gateOrigin.Host) || r.URL.RawPath != "" || path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	if (isWS || r.Method != "GET" && r.Method != "HEAD") && !g.passOrigin(r) {
		http.Error(w, "forbidden", 403)
		return
	}
	if r.Header.Get("Service-Worker") != "" || r.URL.Path == "/sw.js" {
		http.NotFound(w, r)
		return
	}
	if r.Method == "CONNECT" || r.Method == "TRACE" {
		http.Error(w, "forbidden", 403)
		return
	}
	if !g.clientAddr(r).IsValid() {
		http.Error(w, "invalid source address", 400)
		return
	}
	if r.Method == "GET" && serveLoginAsset(w, r) {
		return
	}
	if r.URL.Path == mount+"/login" && r.Method == "GET" {
		g.page(w, 200, "")
		return
	}
	if r.URL.Path == mount+"/password" && r.Method == "POST" {
		if !g.opt.Password {
			http.NotFound(w, r)
			return
		}
		g.password(w, r)
		return
	}
	if r.URL.Path == mount+"/oidc" && r.Method == "GET" {
		if g.opt.OIDC == nil {
			http.NotFound(w, r)
			return
		}
		if !g.allow(g.clientAddr(r), time.Now()) {
			w.Header().Set("Retry-After", "60")
			g.page(w, 429, "尝试次数过多。请稍等一分钟再试。")
			return
		}
		g.opt.OIDC.Begin(w, r)
		return
	}
	if r.URL.Path == mount+"/callback" && r.Method == "GET" {
		if g.opt.OIDC == nil {
			http.NotFound(w, r)
			return
		}
		expected, e := g.opt.OIDC.Finish(w, r)
		if e != nil || expected.UID < g.opt.MinUID || !validUser(expected.Name) {
			g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
			return
		}
		v, e := g.opt.Launcher.Call(r.Context(), LaunchRequest{Op: "login", Mode: "oidc", Username: expected.Name, ExpectedUID: expected.UID, ExpectedGID: expected.GID, RemoteAddr: g.clientAddr(r).String()})
		u, ok := g.replyUser(v)
		if e != nil || !ok || u != expected || !g.createSession(w, u, v.Generation, time.Now()) {
			g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
			return
		}
		http.Redirect(w, r, "/", 303)
		return
	}
	t, s := g.session(r)
	if (r.URL.Path == mount+"/logout" || r.URL.Path == "/api/auth/logout") && r.Method == "POST" {
		if s != nil {
			g.mu.Lock()
			g.closeLocked(s)
			delete(g.sessions, t)
			g.mu.Unlock()
		}
		erase(w)
		if r.URL.Path == "/api/auth/logout" {
			w.WriteHeader(204)
			return
		}
		http.Redirect(w, r, mount+"/login", 303)
		return
	}
	if r.URL.Path == mount || strings.HasPrefix(r.URL.Path, mount+"/") {
		http.NotFound(w, r)
		return
	}
	if s == nil {
		if r.Method == "GET" && !isWS && !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/ws/") {
			http.Redirect(w, r, mount+"/login", 303)
			return
		}
		http.Error(w, "authentication required", 401)
		return
	}
	if r.URL.Path == "/api/auth/status" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"state": "disabled", "multiUser": true, "rpIdValid": false, "hasPasskeyForRpId": false, "passkeyCount": 0, "sessionCount": 1, "recoveryCodesRemaining": 0})
		return
	}
	if r.URL.Path == "/local" || strings.HasPrefix(r.URL.Path, "/local/") || r.URL.Path == "/api/auth" || strings.HasPrefix(r.URL.Path, "/api/auth/") {
		http.NotFound(w, r)
		return
	}
	if !g.opt.Permitted(r) {
		http.NotFound(w, r)
		return
	}
	g.proxy(w, r, s)
}
func (g *Gateway) password(w http.ResponseWriter, r *http.Request) {
	if !g.allow(g.clientAddr(r), time.Now()) {
		w.Header().Set("Retry-After", "60")
		g.page(w, 429, "尝试次数过多。请稍等一分钟再试。")
		return
	}
	select {
	case g.pam <- struct{}{}:
		defer func() { <-g.pam }()
	default:
		g.page(w, 429, "当前登录请求较多，请稍后重试。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || len(r.PostForm["username"]) != 1 || len(r.PostForm["password"]) != 1 {
		g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
		return
	}
	username, password := r.PostForm.Get("username"), r.PostForm.Get("password")
	if !validUser(username) || len(password) == 0 || len(password) > 1024 {
		g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
		return
	}
	v, e := g.opt.Launcher.Call(r.Context(), LaunchRequest{Op: "login", Mode: "pam", Username: username, Password: password, RemoteAddr: g.clientAddr(r).String()})
	u, ok := g.replyUser(v)
	if e != nil || !ok || !g.createSession(w, u, v.Generation, time.Now()) {
		g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
		return
	}
	http.Redirect(w, r, "/", 303)
}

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
func (g *Gateway) proxy(w http.ResponseWriter, r *http.Request, s *clientSession) {
	g.mu.Lock()
	if s.ctx.Err() != nil || g.active[s.user.UID] >= 64 || s.active >= 32 {
		g.mu.Unlock()
		http.Error(w, "session temporarily unavailable", 429)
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
		http.Error(w, "authentication required", 401)
		return
	}
	// Confirm canonical login identity and current worker each time before routing.
	v, e := g.verifyWorker(ctx, s)
	u, ok := g.replyUser(v)
	if e != nil || !ok || u != s.user || v.Generation != s.generation || s.ctx.Err() != nil {
		http.Error(w, "worker unavailable", 503)
		return
	}
	wh := &wrapped{ResponseWriter: w, g: g, s: s}
	defer func() { g.mu.Lock(); delete(s.conns, wh.conn); g.mu.Unlock() }()
	tr := &http.Transport{DialContext: func(c context.Context, _, _ string) (net.Conn, error) { return g.opt.WorkerDial(c, v.WorkerSocket) }, DisableKeepAlives: true, ResponseHeaderTimeout: 10 * time.Second}
	defer tr.CloseIdleConnections()
	p := httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(q *httputil.ProxyRequest) {
			q.SetURL(&url.URL{Scheme: "http", Host: g.gateOrigin.Host})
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
			if proto {
				q.Out.Header.Set("Sec-WebSocket-Protocol", "webmux")
			}
		},
		ModifyResponse: func(res *http.Response) error {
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
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { http.Error(w, "worker unavailable", 503) },
	}
	p.ServeHTTP(wh, r.WithContext(ctx))
}

// Close shuts down in-memory browser sessions without stopping user workers.
// The launcher owns workers independently so a web gateway restart is safe.
func (g *Gateway) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, s := range g.sessions {
		g.closeLocked(s)
		delete(g.sessions, k)
	}
}

// verifyWorker coalesces one short live account check per canonical uid and exact
// worker generation. Static assets and parallel browser streams share it. A
// completed administrator revoke cancels all streams immediately, never by cache TTL.
func (g *Gateway) verifyWorker(ctx context.Context, s *clientSession) (LaunchReply, error) {
	k := validationKey{s.user.UID, s.generation}
	now := time.Now()
	g.mu.Lock()
	current := g.checks[k]
	if current != nil && (current.until.IsZero() || current.until.After(now)) {
		g.mu.Unlock()
		select {
		case <-current.ready:
			return current.result, current.err
		case <-ctx.Done():
			return LaunchReply{}, ctx.Err()
		}
	}
	if len(g.checks) >= maxSessions {
		for key, v := range g.checks {
			if !v.until.IsZero() && !v.until.After(now) {
				delete(g.checks, key)
			}
		}
		if len(g.checks) >= maxSessions {
			g.mu.Unlock()
			return LaunchReply{}, errIPC
		}
	}
	current = &validation{ready: make(chan struct{})}
	g.checks[k] = current
	g.mu.Unlock()
	v, e := g.opt.Launcher.Call(ctx, LaunchRequest{Op: "status", UID: s.user.UID, Username: s.user.Name, Generation: s.generation})
	g.mu.Lock()
	current.result, current.err = v, e
	current.until = time.Now().Add(3 * time.Second)
	close(current.ready)
	g.mu.Unlock()
	return v, e
}
