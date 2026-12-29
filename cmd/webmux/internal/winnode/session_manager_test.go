package winnode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/webbase"
)

type fakeWinLauncher struct {
	mu           sync.Mutex
	validUser    string
	validPass    string
	workerAddr   string
	stoppedSIDs  []string
	activeWorker *WinWorkerHandle
}

func (f *fakeWinLauncher) AuthenticateAndEnsureWorker(_ context.Context, domain, username, password []byte) (WinWorkerHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if string(username) != f.validUser || string(password) != f.validPass {
		return WinWorkerHandle{}, errors.New("logon failed")
	}
	dom := string(domain)
	if dom == "" {
		dom = "CORP"
	}
	h := WinWorkerHandle{
		User: WinUserInfo{
			SID:      "S-1-5-21-1000-2000-3000-1001",
			Domain:   dom,
			Username: string(username),
		},
		SocketPath: f.workerAddr,
		Generation: "gen-1",
	}
	f.activeWorker = &h
	return h, nil
}

func (f *fakeWinLauncher) VerifyWorker(_ context.Context, sid, generation string) (WinWorkerHandle, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.activeWorker == nil || f.activeWorker.User.SID != sid || f.activeWorker.Generation != generation {
		return WinWorkerHandle{}, false
	}
	return *f.activeWorker, true
}

func (f *fakeWinLauncher) StopWorker(_ context.Context, sid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stoppedSIDs = append(f.stoppedSIDs, sid)
	f.activeWorker = nil
	return nil
}

func (f *fakeWinLauncher) Shutdown(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activeWorker = nil
	return nil
}

func tunnelClient(t *testing.T, mgr *SessionManager, id TunnelIdentity, source netip.Addr) *http.Client {
	t.Helper()
	return &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				clientConn, serverConn := net.Pipe()
				go func() {
					_ = mgr.ServeTunnel(context.Background(), serverConn, id, source)
				}()
				return clientConn, nil
			},
		},
	}
}

func mustOrigin(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSessionManagerLifecycleAndProxy(t *testing.T) {
	var seenHost, seenOrigin, seenCookie, seenAuth, seenCustom, seenBase string
	workerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/s/abc12345" {
			c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
				Subprotocols: []string{"webmux"},
			})
			if err != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()
			typ, msg, err := c.Read(r.Context())
			if err != nil {
				return
			}
			_ = c.Write(r.Context(), typ, append([]byte("echo:"), msg...))
			return
		}
		seenHost = r.Host
		seenOrigin = r.Header.Get("Origin")
		seenCookie = r.Header.Get("Cookie")
		seenAuth = r.Header.Get("Authorization")
		seenCustom = r.Header.Get("X-WebMux-Evil")
		seenBase = r.Header.Get(webbase.WorkerHeader)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "bad=1")
		_, _ = w.Write([]byte(`{"sessions":[]}`))
	}))
	defer workerSrv.Close()

	launcher := &fakeWinLauncher{
		validUser:  "alice",
		validPass:  "s3cr3t!",
		workerAddr: workerSrv.Listener.Addr().String(),
	}
	origin := mustOrigin(t, "https://cluster.example.com")
	mgr, err := NewSessionManager(launcher, origin)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	mgr.WorkerDial = func(ctx context.Context, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}

	aliceID := TunnelIdentity{
		Handle:   strings.Repeat("a", 43),
		Subject:  "sub-alice",
		Username: "alice@example.com",
	}
	source := netip.MustParseAddr("198.51.100.10")
	client := tunnelClient(t, mgr, aliceID, source)

	// 1. Initially locked: win-auth/status returns unlocked=false, /api/sessions & /api/auth/status return 428.
	resp, err := client.Get("http://node.local/__webmux/win-auth/status")
	if err != nil {
		t.Fatal(err)
	}
	var status struct {
		Required    bool   `json:"required"`
		Unlocked    bool   `json:"unlocked"`
		Sub         string `json:"sub"`
		OIDCUser    string `json:"oidc_username"`
		WindowsUser string `json:"windows_user"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !status.Required || status.Unlocked || status.Sub != "sub-alice" || status.WindowsUser != "" {
		t.Fatalf("unexpected initial status: code=%d body=%+v", resp.StatusCode, status)
	}

	for _, p := range []string{"/api/sessions", "/api/auth/status"} {
		r, err := client.Get("http://node.local" + p)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusPreconditionRequired {
			t.Fatalf("GET %s while locked: got %d, want 428", p, r.StatusCode)
		}
	}

	// 2. Valid login unlocks (handle, subject).
	loginResp, err := client.Post("http://node.local/__webmux/win-auth/login", "application/json",
		strings.NewReader(`{"domain":"CORP","username":"alice","password":"s3cr3t!"}`))
	if err != nil {
		t.Fatal(err)
	}
	var loginOut struct {
		Unlocked    bool   `json:"unlocked"`
		WindowsUser string `json:"windows_user"`
	}
	if err := json.NewDecoder(loginResp.Body).Decode(&loginOut); err != nil {
		t.Fatal(err)
	}
	_ = loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK || !loginOut.Unlocked || loginOut.WindowsUser != `CORP\alice` {
		t.Fatalf("unexpected login response: code=%d body=%+v", loginResp.StatusCode, loginOut)
	}

	// 3. /api/auth/status returns 200 multiUser disabled state when unlocked.
	authStatusResp, err := client.Get("http://node.local/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	var authStatus map[string]any
	if err := json.NewDecoder(authStatusResp.Body).Decode(&authStatus); err != nil {
		t.Fatal(err)
	}
	_ = authStatusResp.Body.Close()
	if authStatusResp.StatusCode != http.StatusOK || authStatus["state"] != "disabled" || authStatus["multiUser"] != true {
		t.Fatalf("unexpected /api/auth/status: code=%d body=%+v", authStatusResp.StatusCode, authStatus)
	}

	// 4. Proxied HTTP request rewrites Host/Origin, strips unsafe headers, keeps WorkerHeader, strips Set-Cookie.
	req, _ := http.NewRequest(http.MethodGet, "http://node.local/api/sessions", nil)
	req.Header.Set("Origin", "https://other.example.com")
	req.Header.Set("Cookie", "session=secret")
	req.Header.Set("Authorization", "Bearer topsecret")
	req.Header.Set("X-WebMux-Evil", "inject")
	req.Header.Set(webbase.WorkerHeader, "/mux")
	proxyResp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(proxyResp.Body)
	_ = proxyResp.Body.Close()
	if proxyResp.StatusCode != http.StatusOK || string(body) != `{"sessions":[]}` {
		t.Fatalf("unexpected proxied response: code=%d body=%q", proxyResp.StatusCode, body)
	}
	if seenHost != "cluster.example.com" || seenOrigin != "https://cluster.example.com" {
		t.Fatalf("unexpected rewritten host/origin: host=%q origin=%q", seenHost, seenOrigin)
	}
	if seenCookie != "" || seenAuth != "" || seenCustom != "" {
		t.Fatalf("sensitive headers leaked: cookie=%q auth=%q custom=%q", seenCookie, seenAuth, seenCustom)
	}
	if seenBase != "/mux" {
		t.Fatalf("expected preserved WorkerHeader '/mux', got %q", seenBase)
	}
	if proxyResp.Header.Get("Set-Cookie") != "" {
		t.Fatalf("expected Set-Cookie stripped from worker response")
	}

	// 5. Blocked routes return 404 even when unlocked.
	for _, blocked := range []string{"/local/test", "/api/auth/login", "/__webmux/other"} {
		r, err := client.Get("http://node.local" + blocked)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s: got %d, want 404", blocked, r.StatusCode)
		}
	}

	// 6. WebSocket proxy works over unlocked tunnel.
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel()
	wsConn, _, err := websocket.Dial(wsCtx, "ws://node.local/ws/s/abc12345", &websocket.DialOptions{
		HTTPClient:   client,
		Subprotocols: []string{"webmux"},
		HTTPHeader:   http.Header{"Origin": []string{"https://cluster.example.com"}},
	})
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	if err := wsConn.Write(wsCtx, websocket.MessageText, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	_, reply, err := wsConn.Read(wsCtx)
	if err != nil {
		t.Fatal(err)
	}
	if string(reply) != "echo:hello" {
		t.Fatalf("unexpected ws reply: %q", reply)
	}
	_ = wsConn.Close(websocket.StatusNormalClosure, "")

	// 7. Different OIDC subject or handle remains locked (cannot reuse alice's worker).
	otherSubject := TunnelIdentity{Handle: aliceID.Handle, Subject: "sub-bob", Username: "bob@example.com"}
	otherHandle := TunnelIdentity{Handle: strings.Repeat("b", 43), Subject: aliceID.Subject, Username: aliceID.Username}
	for _, other := range []TunnelIdentity{otherSubject, otherHandle} {
		otherClient := tunnelClient(t, mgr, other, source)
		r, err := otherClient.Get("http://node.local/api/sessions")
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusPreconditionRequired {
			t.Fatalf("identity %+v unexpectedly unlocked: got %d, want 428", other, r.StatusCode)
		}
	}

	// 8. Logout re-locks the session handle without stopping the worker process.
	logoutResp, err := client.Post("http://node.local/__webmux/win-auth/logout", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout got %d, want 204", logoutResp.StatusCode)
	}
	if len(launcher.stoppedSIDs) != 0 {
		t.Fatalf("logout must not kill worker PTYs, stopped=%v", launcher.stoppedSIDs)
	}
	afterLogout, err := client.Get("http://node.local/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	_ = afterLogout.Body.Close()
	if afterLogout.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("after logout got %d, want 428", afterLogout.StatusCode)
	}
}

func TestSessionManagerInvalidCredentialsRateLimitAndExpiry(t *testing.T) {
	launcher := &fakeWinLauncher{validUser: "alice", validPass: "goodpass", workerAddr: "127.0.0.1:1"}
	mgr, err := NewSessionManager(launcher, mustOrigin(t, "https://cluster.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	mgr.Now = func() time.Time { return now }

	id := TunnelIdentity{Handle: strings.Repeat("c", 43), Subject: "sub-alice", Username: "alice"}
	ip1 := netip.MustParseAddr("198.51.100.20")
	ip2 := netip.MustParseAddr("198.51.100.21")
	c1 := tunnelClient(t, mgr, id, ip1)
	c2 := tunnelClient(t, mgr, id, ip2)

	// 12 failed attempts return 401; 13th triggers 429 rate limit.
	for i := range loginRateLimit {
		resp, err := c1.Post("http://node.local/__webmux/win-auth/login", "application/json",
			bytes.NewReader([]byte(`{"username":"alice","password":"wrong"}`)))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i+1, resp.StatusCode)
		}
	}
	limited, err := c1.Post("http://node.local/__webmux/win-auth/login", "application/json",
		bytes.NewReader([]byte(`{"username":"alice","password":"goodpass"}`)))
	if err != nil {
		t.Fatal(err)
	}
	_ = limited.Body.Close()
	if limited.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("13th attempt: got %d, want 429", limited.StatusCode)
	}

	// Session remains locked after failed attempts.
	lockedResp, err := c1.Get("http://node.local/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	_ = lockedResp.Body.Close()
	if lockedResp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 after failed logins, got %d", lockedResp.StatusCode)
	}

	// Distinct IP succeeds.
	okResp, err := c2.Post("http://node.local/__webmux/win-auth/login", "application/json",
		bytes.NewReader([]byte(`{"username":"alice","password":"goodpass"}`)))
	if err != nil {
		t.Fatal(err)
	}
	_ = okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("distinct IP login got %d, want 200", okResp.StatusCode)
	}

	// Advance clock past 12h session expiry -> re-locked.
	now = now.Add(sessionTTL + time.Minute)
	expiredResp, err := c2.Get("http://node.local/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_ = expiredResp.Body.Close()
	if expiredResp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 after expiry, got %d", expiredResp.StatusCode)
	}
}
