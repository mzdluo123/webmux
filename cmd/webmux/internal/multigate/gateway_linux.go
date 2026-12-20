//go:build linux

// Package multigate implements the opt-in, unprivileged WebMux gateway.
package multigate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/webbase"
)

const mount = "/__webmux"
const cookieName = "__Host-webmux-multi"
const maxSessions = 4096

// OIDC must be backed by the expected issuer configuration; its adapter owns PKCE, state,
// nonce, ID-token issuer/audience/expiry verification and claim-to-account binding.
type OIDC interface {
	Begin(http.ResponseWriter, *http.Request)
	Finish(http.ResponseWriter, *http.Request) (User, error)
}
type Options struct {
	Origin         string
	BasePath       string
	WorkerDir      string
	Launcher       Launcher
	OIDC           OIDC
	Password       bool
	MinUID         uint32
	TrustedProxies []netip.Prefix
	Permitted      func(*http.Request) bool
	EmbeddedBundle http.HandlerFunc
	// Tests can inject an unprivileged Unix fixture; production defaults to validating root binder.
	WorkerDial func(context.Context, string) (net.Conn, error)
}
type clientSession struct {
	user            User
	browserScope    string
	browserExpected string
	generation      string
	expires         time.Time
	cancel          context.CancelFunc
	ctx             context.Context
	conns           map[net.Conn]struct{}
	active          int
}
type attempt struct {
	window time.Time
	n      int
}
type validationKey struct {
	uid        uint32
	generation string
	source     netip.Addr
}
type validation struct {
	ready  chan struct{}
	until  time.Time
	result LaunchReply
	err    error
}
type Gateway struct {
	opt             Options
	gateOrigin      *url.URL
	browserScopeKey [32]byte
	base            webbase.Prefix
	mounted         http.Handler
	mu              sync.Mutex
	sessions        map[string]*clientSession
	revoked         map[uint32]User
	revoking        map[uint32]*User
	active          map[uint32]int
	checks          map[validationKey]*validation
	limits          map[netip.Addr]attempt
	pam             chan struct{}
	bundleSlots     chan struct{}
}

func New(o Options) (*Gateway, error) {
	u, e := url.Parse(o.Origin)
	base, pathErr := webbase.Parse(o.BasePath)
	if e != nil || pathErr != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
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
	var browserScopeKey [32]byte
	if _, err := rand.Read(browserScopeKey[:]); err != nil {
		return nil, errors.New("browser storage scope unavailable")
	}
	g := &Gateway{browserScopeKey: browserScopeKey, bundleSlots: make(chan struct{}, maxDirectBundleResponses), opt: o, gateOrigin: u, base: base, sessions: make(map[string]*clientSession), revoked: make(map[uint32]User), revoking: make(map[uint32]*User),
		active: make(map[uint32]int), checks: make(map[validationKey]*validation), limits: make(map[netip.Addr]attempt), pam: make(chan struct{}, 16)}
	g.mounted = base.Handler(http.HandlerFunc(g.serveHTTP))
	return g, nil
}
func validUser(s string) bool {
	if len(s) == 0 || len(s) > 128 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, c := range s {
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		if !letter && !digit && !strings.ContainsRune("_.@-", c) {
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
func (g *Gateway) erase(w http.ResponseWriter) {
	http.SetCookie(w, g.base.Cookie(cookieName, "", -1))
}
func (g *Gateway) retireBrowserSession(token string, session *clientSession) {
	if session == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.sessions[token] == session {
		g.closeLocked(session)
		delete(g.sessions, token)
	}
}

func (g *Gateway) closeLocked(s *clientSession) {
	s.cancel()
	for c := range s.conns {
		_ = c.Close()
	}
}
func (g *Gateway) createSession(w http.ResponseWriter, u User, generation string, now time.Time, actor verifiedActor) bool {
	scope, ok := g.browserScope(actor, u, generation)
	if !ok {
		return false
	}
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		return false
	}
	var expected [32]byte
	if _, err := rand.Read(expected[:]); err != nil {
		return false
	}
	t := hex.EncodeToString(b[:])
	g.mu.Lock()
	defer g.mu.Unlock()
	pending := g.revoking[u.UID]
	if _, stop := g.revoked[u.UID]; stop || (pending != nil && pending.Name == u.Name) {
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
	sess := &clientSession{user: u, browserScope: scope, browserExpected: encodeBrowserScope(expected[:]), generation: generation, expires: expires, cancel: cancel, ctx: ctx, conns: make(map[net.Conn]struct{})}
	g.sessions[t] = sess
	context.AfterFunc(ctx, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.sessions[t] == sess {
			g.closeLocked(sess)
			delete(g.sessions, t)
		}
	})
	http.SetCookie(w, g.base.Cookie(cookieName, t, 43200))
	return true
}
func (g *Gateway) session(r *http.Request) (string, *clientSession) {
	c, e := r.Cookie(g.base.Cookie(cookieName, "", 0).Name)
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

// Revoke is only called on the local root-authenticated administrator path.
// A current browser session proves the canonical identity and may be cut at
// once. Without one, a successful launcher reply must validate the target
// before any permanent local deny can be recorded.
func (g *Gateway) Revoke(ctx context.Context, u User) error {
	if u.UID < g.opt.MinUID || !validUser(u.Name) {
		return errors.New("invalid revoke identity")
	}
	g.mu.Lock()
	if current, denied := g.revoked[u.UID]; denied && current.Name != u.Name {
		g.mu.Unlock()
		return errors.New("revoke identity does not match the canonical account")
	}
	active := false
	for _, session := range g.sessions {
		if session.user.UID != u.UID || session.ctx.Err() != nil {
			continue
		}
		if session.user.Name != u.Name {
			g.mu.Unlock()
			return errors.New("revoke identity does not match the active account")
		}
		active = true
	}
	if _, pending := g.revoking[u.UID]; pending {
		g.mu.Unlock()
		return errors.New("worker revocation is already pending")
	}
	// Block a racing login only for this exact pair while the launcher checks it.
	owner := &u
	g.revoking[u.UID] = owner
	if active {
		g.revokeLocked(u)
	}
	g.mu.Unlock()

	result, err := g.opt.Launcher.Call(ctx, LaunchRequest{Op: "stop", UID: u.UID, Username: u.Name})
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.revoking[u.UID] == owner {
		delete(g.revoking, u.UID)
	}
	if err != nil || !result.OK {
		return errors.New("worker stop not confirmed")
	}
	g.revokeLocked(u)
	return nil
}

// revokeLocked invalidates sessions of the confirmed account. The broker owns
// the durable UID deny; remove current-generation cache entries so they cannot
// outlive a revocation within this process.
func (g *Gateway) revokeLocked(u User) {
	g.revoked[u.UID] = u
	for k := range g.checks {
		if k.uid == u.UID {
			delete(g.checks, k)
		}
	}
	for token, session := range g.sessions {
		if session.user.UID == u.UID && session.user.Name == u.Name {
			g.closeLocked(session)
			delete(g.sessions, token)
		}
	}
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
// worker generation and trusted client source. Static assets and parallel browser
// streams from the same source share it. A
// completed administrator revoke cancels all streams immediately, never by cache TTL.
func (g *Gateway) verifyWorker(ctx context.Context, s *clientSession, source netip.Addr) (LaunchReply, error) {
	if !source.IsValid() {
		return LaunchReply{}, errIPC
	}
	k := validationKey{s.user.UID, s.generation, source}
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
	v, e := g.opt.Launcher.Call(ctx, LaunchRequest{Op: "status", UID: s.user.UID, Username: s.user.Name, Generation: s.generation, RemoteAddr: source.String()})
	g.mu.Lock()
	current.result, current.err = v, e
	current.until = time.Now().Add(3 * time.Second)
	if e != nil && ctx.Err() != nil && g.checks[k] == current {
		// A disconnected caller must not cache its error for a reconnect.
		delete(g.checks, k)
	}
	close(current.ready)
	g.mu.Unlock()
	return v, e
}
