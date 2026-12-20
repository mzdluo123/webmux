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

func (fakeOIDC) Begin(http.ResponseWriter, *http.Request)                  {}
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
	g.checks[validationKey{1001, generationA}].until = time.Now().Add(-time.Millisecond)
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
