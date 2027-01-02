//go:build linux

package multigate

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const fixtureOrigin = "https://webmux.fixture.test"
const generationA = "00823456789abcdef0123456789abcde"
const generationB = "01823456789abcdef0123456789abcde"

type launcherFixture struct {
	mu                      sync.Mutex
	dir                     string
	logins, stops, statuses int
	statusSources           []string
	users                   map[string]User
	generated               map[string]string
}

func (f *launcherFixture) Call(_ context.Context, r LaunchRequest) (LaunchReply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[r.Username]
	if !ok {
		return LaunchReply{Error: "denied"}, nil
	}
	gen := f.generated[r.Username]
	switch r.Op {
	case "login":
		f.logins++
	case "status":
		f.statuses++
		f.statusSources = append(f.statusSources, r.RemoteAddr)
		if r.UID != u.UID || r.Generation != gen {
			return LaunchReply{Error: "denied"}, nil
		}
	case "stop":
		f.stops++
		if r.UID != u.UID {
			return LaunchReply{Error: "denied"}, nil
		}
		return LaunchReply{OK: true}, nil
	default:
		return LaunchReply{}, errors.New("unknown operation")
	}
	return LaunchReply{OK: true, UID: u.UID, GID: u.GID, Username: u.Name, Generation: gen, WorkerSocket: filepath.Join(f.dir, fmt.Sprintf("%d-%s.sock", u.UID, gen))}, nil
}

type fakeOIDC struct{ expected User }

func (fakeOIDC) Begin(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "https://issuer.example/auth", http.StatusFound)
}

func (o fakeOIDC) Finish(http.ResponseWriter, *http.Request) (User, error) { return o.expected, nil }
func gatewayFixture(t *testing.T, password bool) (*Gateway, *launcherFixture) {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "wm-gate-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(d); err != nil {
			t.Error(err)
		}
	})
	f := &launcherFixture{dir: d, users: map[string]User{"alice": {1001, 2001, "alice"}, "bob": {1002, 2002, "bob"}, "alias0": {0, 2003, "alias0"}}, generated: map[string]string{"alice": generationA, "bob": generationB, "alias0": generationB}}
	for _, name := range []string{"alice", "bob"} {
		u := f.users[name]
		socket := filepath.Join(d, fmt.Sprintf("%d-%s.sock", u.UID, f.generated[name]))
		l, e := net.Listen("unix", socket)
		if e != nil {
			t.Fatal(e)
		}
		srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Webmux-Uid") != "" {
				t.Error("client credentials or identity reached worker")
			}
			w.Header().Set("Set-Cookie", "forged=a; Path=/")
			fmt.Fprint(w, u.Name)
		})}
		go srv.Serve(l)
		t.Cleanup(func() { srv.Close() })
	}
	g, e := New(Options{Origin: fixtureOrigin, WorkerDir: d, Launcher: f, OIDC: fakeOIDC{f.users["alice"]}, Password: password, Permitted: func(r *http.Request) bool { return r.URL.Path == "/" || r.URL.Path == "/ws/sessions" }, WorkerDial: func(ctx context.Context, dst string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", dst)
	}})
	if e != nil {
		t.Fatal(e)
	}
	return g, f
}
func request(g *Gateway, method, p, body, origin, addr string, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, fixtureOrigin+p, strings.NewReader(body))
	r.RemoteAddr = addr
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c != nil {
		r.AddCookie(c)
	}
	r.Header.Set("X-WebMux-UID", "0")
	r.Header.Set("Authorization", "ignored")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	return w
}
func login(t *testing.T, g *Gateway, user, ip string) *http.Cookie {
	t.Helper()
	p := url.Values{"username": {user}, "password": {"fixture"}}
	w := request(g, "POST", mount+"/password", p.Encode(), fixtureOrigin, ip, nil)
	if w.Code != 303 {
		t.Fatalf("login %s: %d", user, w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName && c.HttpOnly && c.Secure {
			return c
		}
	}
	t.Fatal("no secure login cookie")
	return nil
}
func TestUsersHaveSeparateWorkersAndLogoutDoesNotStop(t *testing.T) {
	g, f := gatewayFixture(t, true)
	a := login(t, g, "alice", "198.51.100.1:1")
	b := login(t, g, "bob", "198.51.100.2:1")
	for c, who := range map[*http.Cookie]string{a: "alice", b: "bob"} {
		w := request(g, "GET", "/", "", "", "198.51.100.1:1", c)
		if w.Code != 200 || w.Body.String() != who || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("misroute for %s: %d %s", who, w.Code, w.Body)
		}
	}
	if w := request(g, "GET", "/local/v1/token", "", "", "198.51.100.1:1", a); w.Code != 404 {
		t.Fatal("local token route escaped")
	}
	if w := request(g, "POST", mount+"/logout", "", fixtureOrigin, "198.51.100.1:1", a); w.Code != 303 {
		t.Fatal("logout did not complete")
	}
	if f.stops != 0 {
		t.Fatal("normal logout stopped worker")
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.2:1", b); w.Code != 200 || w.Body.String() != "bob" {
		t.Fatal("logout affected another user")
	}
}
func TestSSOOnlyClosesPasswordSurface(t *testing.T) {
	g, f := gatewayFixture(t, false)
	w := request(g, "GET", mount+"/login", "", "", "198.51.100.2:1", nil)
	if strings.Contains(w.Body.String(), "password") || !strings.Contains(w.Body.String(), mount+"/oidc") {
		t.Fatal("wrong login controls")
	}
	w = request(g, "POST", mount+"/password", "username=alice&password=ignored", fixtureOrigin, "198.51.100.2:1", nil)
	if w.Code != 404 || f.logins != 0 {
		t.Fatal("PAM password path still executed")
	}
}
func TestRootAliasAndOriginDenied(t *testing.T) {
	g, f := gatewayFixture(t, true)
	w := request(g, "POST", mount+"/password", "username=alias0&password=ignored", fixtureOrigin, "198.51.100.2:1", nil)
	if w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Fatal("UID zero passed")
	}
	w = request(g, "POST", mount+"/password", "username=alice&password=ignored", "https://not.fixture.test", "198.51.100.2:1", nil)
	if w.Code != 403 || f.logins != 1 {
		t.Fatal("cross-origin launch passed")
	}
}
func TestSourceRateLimitDoesNotLockAccount(t *testing.T) {
	g, _ := gatewayFixture(t, true)
	for i := 0; i < 12; i++ {
		request(g, "POST", mount+"/password", "username=target&password=ignored", fixtureOrigin, "198.51.100.3:1", nil)
	}
	w := request(g, "POST", mount+"/password", "username=alice&password=ignored", fixtureOrigin, "198.51.100.3:800", nil)
	if w.Code != 429 {
		t.Fatal("source exhausted but not blocked")
	}
	_ = login(t, g, "alice", "198.51.100.4:1")
}
func TestRevocationAndGenerationChangeDoNotRouteOldSession(t *testing.T) {
	g, f := gatewayFixture(t, true)
	a := login(t, g, "alice", "198.51.100.1:1")
	b := login(t, g, "bob", "198.51.100.2:1")
	f.mu.Lock()
	f.generated["alice"] = generationB
	f.mu.Unlock()
	if w := request(g, "GET", "/", "", "", "198.51.100.1:1", a); w.Code != 503 {
		t.Fatal("stale generation routed")
	}
	if e := g.Revoke(context.Background(), f.users["alice"]); e != nil {
		t.Fatal(e)
	}
	if f.stops != 1 {
		t.Fatal("revocation missing stop")
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.1:1", a); w.Code != 303 {
		t.Fatal("revoked cookie still valid")
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.2:1", b); w.Code != 200 {
		t.Fatal("revocation affected another user")
	}
}
func TestWireIsStrictlyNamed(t *testing.T) {
	b, e := json.Marshal(LaunchRequest{Version: 1, Op: "status", Username: "alice", UID: 1001, Generation: generationA})
	if e != nil {
		t.Fatal(e)
	}
	for _, k := range []string{"v", "op", "username", "uid", "generation"} {
		if !strings.Contains(string(b), "\""+k+"\"") {
			t.Fatal(k)
		}
	}
}

func TestWorkerStatusCachePerBindingAndTTL(t *testing.T) {
	g, f := gatewayFixture(t, true)
	a := login(t, g, "alice", "198.51.100.1:1")
	b := login(t, g, "bob", "198.51.100.2:1")
	for i := 0; i < 4; i++ {
		if w := request(g, "GET", "/", "", "", "198.51.100.1:1", a); w.Code != 200 {
			t.Fatal("Alice not ready")
		}
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.2:1", b); w.Code != 200 {
		t.Fatal("Bob not ready")
	}
	if f.statuses != 2 {
		t.Fatalf("want 2 status checks, got %d", f.statuses)
	}
	g.mu.Lock()
	g.checks[validationKey{1001, generationA, netip.MustParseAddr("198.51.100.1")}].until = time.Now().Add(-time.Millisecond)
	g.mu.Unlock()
	f.mu.Lock()
	f.generated["alice"] = generationB
	f.mu.Unlock()
	if w := request(g, "GET", "/", "", "", "198.51.100.1:1", a); w.Code != 503 {
		t.Fatal("expired validation reused or crossed generation")
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.2:1", b); w.Code != 200 {
		t.Fatal("Alice generation change harmed Bob")
	}
	if f.statuses != 3 {
		t.Fatalf("want 3 status checks, got %d", f.statuses)
	}
}

type fixtureHijacker struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (f fixtureHijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return f.conn, bufio.NewReadWriter(bufio.NewReader(f.conn), bufio.NewWriter(f.conn)), nil
}
func TestHardRevokeClosesAlreadyHijackedStream(t *testing.T) {
	g, f := gatewayFixture(t, true)
	a := login(t, g, "alice", "198.51.100.1:1")
	req := httptest.NewRequest("GET", fixtureOrigin+"/ws/sessions", nil)
	req.AddCookie(a)
	_, sess := g.session(req)
	if sess == nil {
		t.Fatal("expected authenticated test session")
	}
	x, y := net.Pipe()
	defer x.Close()
	defer y.Close()
	w := wrapped{ResponseWriter: fixtureHijacker{httptest.NewRecorder(), x}, g: g, s: sess}
	if _, _, e := w.Hijack(); e != nil {
		t.Fatal(e)
	}
	if err := g.Revoke(context.Background(), f.users["alice"]); err != nil {
		t.Fatal(err)
	}
	_ = y.SetReadDeadline(time.Now().Add(time.Second))
	if _, e := y.Read(make([]byte, 1)); !errors.Is(e, io.EOF) {
		t.Fatalf("revoked client stream remained open: %v", e)
	}
}

func TestRevocationRejectsMismatchedActiveAccount(t *testing.T) {
	g, f := gatewayFixture(t, true)
	alice := login(t, g, "alice", "198.51.100.1:1")
	bob := login(t, g, "bob", "198.51.100.2:1")
	if err := g.Revoke(context.Background(), User{UID: 1001, Name: "bob"}); err == nil {
		t.Fatal("revoked a different account than the canonical session")
	}
	if f.stops != 0 {
		t.Fatal("local identity mismatch reached the launcher")
	}
	for cookie, account := range map[*http.Cookie]string{alice: "alice", bob: "bob"} {
		w := request(g, "GET", "/", "", "", "198.51.100.1:1", cookie)
		if w.Code != http.StatusOK || w.Body.String() != account {
			t.Fatalf("%s was affected by an invalid revoke: %d %s", account, w.Code, w.Body)
		}
	}
}

func TestRevocationOfUnknownIdlePairDoesNotPoisonUID(t *testing.T) {
	g, f := gatewayFixture(t, true)
	if err := g.Revoke(context.Background(), User{UID: 1001, Name: "bob"}); err == nil {
		t.Fatal("launcher denied the idle pair but gateway reported success")
	}
	if f.stops != 1 {
		t.Fatal("idle revocation did not reach the authoritative launcher")
	}
	_ = login(t, g, "alice", "198.51.100.1:1")
}

func TestConfirmedRevocationOfIdlePairBlocksLogin(t *testing.T) {
	g, _ := gatewayFixture(t, true)
	if err := g.Revoke(context.Background(), User{UID: 1001, Name: "alice"}); err != nil {
		t.Fatalf("authoritative idle revoke: %v", err)
	}
	w := request(g, "POST", mount+"/password", "username=alice&password=fixture", fixtureOrigin, "198.51.100.1:1", nil)
	if w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Fatal("confirmed idle revoke permitted a new browser session")
	}
}

type stopUnavailableLauncher struct{ Launcher }

func (l stopUnavailableLauncher) Call(ctx context.Context, r LaunchRequest) (LaunchReply, error) {
	if r.Op == "stop" {
		return LaunchReply{Error: "unavailable"}, nil
	}
	return l.Launcher.Call(ctx, r)
}

func TestVerifiedActiveRevocationStillCutsBrowserOnUnavailableStop(t *testing.T) {
	g, f := gatewayFixture(t, true)
	g.opt.Launcher = stopUnavailableLauncher{f}
	alice := login(t, g, "alice", "198.51.100.1:1")
	bob := login(t, g, "bob", "198.51.100.2:1")
	if err := g.Revoke(context.Background(), User{UID: 1001, Name: "alice"}); err == nil {
		t.Fatal("a failed worker stop was reported as successful")
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.1:1", alice); w.Code != http.StatusSeeOther {
		t.Fatal("verified active target retained access after stop failed")
	}
	if w := request(g, "GET", "/", "", "", "198.51.100.2:1", bob); w.Code != http.StatusOK {
		t.Fatal("failed stop disrupted another valid user")
	}
}

type pendingStopLauncher struct {
	Launcher
	started chan struct{}
	release chan struct{}
}

func (l pendingStopLauncher) Call(ctx context.Context, r LaunchRequest) (LaunchReply, error) {
	if r.Op == "stop" {
		select {
		case l.started <- struct{}{}:
		default:
		}
		select {
		case <-l.release:
		case <-ctx.Done():
			return LaunchReply{}, ctx.Err()
		}
	}
	return l.Launcher.Call(ctx, r)
}

func TestOverlappingRevokeCannotClearPendingOwner(t *testing.T) {
	g, f := gatewayFixture(t, true)
	pending := pendingStopLauncher{f, make(chan struct{}, 1), make(chan struct{})}
	g.opt.Launcher = pending
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	target := User{UID: 1001, Name: "alice"}
	go func() { result <- g.Revoke(ctx, target) }()
	select {
	case <-pending.started:
	case <-ctx.Done():
		t.Fatal("first revoke did not reach the launcher")
	}
	g.mu.Lock()
	owner := g.revoking[target.UID]
	g.mu.Unlock()
	if owner == nil || g.Revoke(ctx, target) == nil {
		t.Fatal("overlapping revoke should leave first request in progress")
	}
	g.mu.Lock()
	stillOwner := g.revoking[target.UID]
	g.mu.Unlock()
	if stillOwner != owner {
		t.Fatal("overlapping revoke replaced the first request's guard")
	}
	w := request(g, "POST", mount+"/password", "username=alice&password=fixture", fixtureOrigin, "198.51.100.1:1", nil)
	if w.Code != http.StatusUnauthorized || len(w.Result().Cookies()) != 0 {
		t.Fatal("new session issued while the confirmed target was pending")
	}
	_ = login(t, g, "bob", "198.51.100.2:1")
	close(pending.release)
	if err := <-result; err != nil {
		t.Fatalf("first revoke failed: %v", err)
	}
	g.mu.Lock()
	stillOwner = g.revoking[target.UID]
	g.mu.Unlock()
	if stillOwner != nil {
		t.Fatal("completed owner did not remove its guard")
	}
}

func TestAccountStatusSourceMatchesTrustedPeerAndCacheScope(t *testing.T) {
	g, f := gatewayFixture(t, true)
	g.opt.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	session := login(t, g, "alice", "198.51.100.1:1")
	do := func(remote, forwarded string) {
		t.Helper()
		r := httptest.NewRequest("GET", fixtureOrigin+"/", nil)
		r.RemoteAddr = remote
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		r.AddCookie(session)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("worker request failed: %d", w.Code)
		}
	}
	do("198.51.100.1:1", "203.0.113.15")          // untrusted forwarding ignored
	do("[::ffff:198.51.100.1]:2", "203.0.113.20") // same normalized direct source
	do("198.51.100.2:1", "")                      // same cookie, new real source
	do("192.0.2.10:1", "203.0.113.40, 192.0.2.3") // trusted chain validates client
	want := []string{"198.51.100.1", "198.51.100.2", "203.0.113.40"}
	if strings.Join(f.statusSources, ",") != strings.Join(want, ",") {
		t.Fatalf("account check sources = %q; want %q", f.statusSources, want)
	}
}

type canceledStatusLauncher struct {
	Launcher
	first chan struct{}
}

func (l canceledStatusLauncher) Call(ctx context.Context, req LaunchRequest) (LaunchReply, error) {
	if req.Op == "status" {
		select {
		case l.first <- struct{}{}:
			<-ctx.Done()
			return LaunchReply{}, ctx.Err()
		default:
		}
	}
	return l.Launcher.Call(ctx, req)
}

func TestCanceledStatusDoesNotPoisonSameSourceReconnect(t *testing.T) {
	g, f := gatewayFixture(t, true)
	// Do not drain the buffered marker; it reserves just the first check.
	l := canceledStatusLauncher{Launcher: f, first: make(chan struct{}, 1)}
	g.opt.Launcher = l
	source := netip.MustParseAddr("198.51.100.1")
	session := &clientSession{user: f.users["alice"], generation: generationA}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancel()
	if _, err := g.verifyWorker(ctx, session, source); !errors.Is(err, context.Canceled) {
		t.Fatalf("disconnected caller got %v", err)
	}
	v, err := g.verifyWorker(context.Background(), session, source)
	if err != nil || !v.OK {
		t.Fatalf("reconnect reused aborted caller result: reply=%v err=%v", v.OK, err)
	}
	if f.statuses != 1 {
		t.Fatalf("reconnect did not make a fresh launcher check: %d", f.statuses)
	}
}

func TestClusterNodeRequiresVerifiedPeer(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://example.org/", nil)
	r.Header.Set(identityHeader, "invalid")
	if (&Gateway{}).clusterSession(r, netip.MustParseAddr("192.0.2.1")) != nil {
		t.Fatal("unverified request")
	}
}
