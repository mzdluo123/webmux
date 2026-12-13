package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/rainchan/webmux/internal/attentionkind"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/featureapi"
	"github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/forward"
	"github.com/rainchan/webmux/internal/hostproxy"
	"github.com/rainchan/webmux/internal/hub"
	"github.com/rainchan/webmux/internal/push"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/sessioncreate"
	"github.com/rainchan/webmux/internal/settings"
)

func startTestWebMuxInstance(t *testing.T, token string, hosts []config.HostConfig, onAlert func(push.Alert)) (*httptest.Server, *session.Manager, *forward.Service, *hostproxy.Aggregator) {
	t.Helper()
	stateDir := t.TempDir()
	cfg := config.Config{
		Listen:           "127.0.0.1:0",
		Token:            token,
		ScrollbackBytes:  64 * 1024,
		HandoffTokenCap:  4096,
		DefaultCwd:       stateDir,
		StateDir:         stateDir,
		IdleAfterSeconds: 30,
		Hosts:            hosts,
	}
	mgr := session.NewManager(session.Options{
		ScrollbackBytes: cfg.ScrollbackBytes,
		IdleAfter:       time.Duration(cfg.IdleAfterSeconds) * time.Second,
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		mgr.Shutdown(ctx)
	})
	prefs := settings.Open(stateDir)
	t.Cleanup(prefs.Close)
	fwd := forward.New(forward.Config{ProbeInterval: time.Hour})
	t.Cleanup(fwd.Close)
	create := sessioncreate.New(mgr, sessioncreate.Options{DefaultCwd: cfg.DefaultCwd})
	proj := featurewire.Projection{Forward: fwd}
	ctrl := featureapi.Bind(featureapi.Deps{
		Config:         cfg,
		Manager:        mgr,
		Settings:       prefs,
		Forward:        fwd,
		ProjectSession: proj.Session,
	})

	capsFn := func() contract.Capabilities {
		return contract.Capabilities{
			Version: 1,
			Features: []contract.FeatureStatus{
				{ID: "workspace", Enabled: true, Status: "ready"},
				{ID: "forward", Enabled: true, Status: "ready"},
				{ID: "disabled_mod", Enabled: false, Status: "disabled"},
			},
		}
	}

	var agg *hostproxy.Aggregator
	if len(hosts) > 0 {
		agg = hostproxy.New(hostproxy.Options{
			LocalName:     "Primary",
			LocalPlatform: "windows",
			Config:        cfg,
			Manager:       mgr,
			Forward:       fwd,
			Capabilities:  capsFn,
			OnAlert:       onAlert,
			Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		agg.Start(context.Background())
		t.Cleanup(agg.Close)
	}

	handler := New(Deps{
		Config:            cfg,
		Manager:           mgr,
		Create:            create,
		Settings:          prefs,
		Sessions:          ctrl,
		Contributions:     ctrl.Contributions(),
		Capabilities:      capsFn,
		ProjectSession:    proj.Session,
		SessionProjection: hub.Options{Project: proj.Session, SubscribeForwards: proj.SubscribeForwards, Forwards: proj.Forwards},
		Hosts:             agg,
	})
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts, mgr, fwd, agg
}

func TestMultiHostCatalogProxyAndSecurityBoundaries(t *testing.T) {
	const primaryToken = "primary-token-secret"
	const downstreamToken = "downstream-token-secret"

	downstream, downstreamMgr, _, _ := startTestWebMuxInstance(t, downstreamToken, nil, nil)

	var alertMu sync.Mutex
	var alerts []push.Alert
	primary, _, _, _ := startTestWebMuxInstance(t, primaryToken, []config.HostConfig{{
		ID:       "wsl",
		Name:     "WSL Ubuntu",
		URL:      downstream.URL,
		Token:    downstreamToken,
		Platform: "wsl",
	}}, func(a push.Alert) {
		alertMu.Lock()
		alerts = append(alerts, a)
		alertMu.Unlock()
	})

	// Wait until primary watcher observes downstream online via /ws/sessions.
	waitUntil(t, 5*time.Second, func() bool {
		resp := doAuthedRequest(t, http.MethodGet, primary.URL+"/api/hosts", primaryToken, primary.URL, nil)
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return false
		}
		var list contract.HostListResponse
		if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
			return false
		}
		for _, h := range list.Hosts {
			if h.ID == "wsl" && h.Online {
				return true
			}
		}
		return false
	})

	// 1. Catalog response exposes safe metadata only, never tokens or internal URLs.
	resp := doAuthedRequest(t, http.MethodGet, primary.URL+"/api/hosts", primaryToken, primary.URL, nil)
	rawBody, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/hosts: status %d body %s", resp.StatusCode, rawBody)
	}
	if strings.Contains(string(rawBody), downstreamToken) || strings.Contains(string(rawBody), downstream.URL) {
		t.Fatalf("GET /api/hosts leaked secret or upstream URL: %s", rawBody)
	}
	var catalog contract.HostListResponse
	if err := json.Unmarshal(rawBody, &catalog); err != nil {
		t.Fatal(err)
	}
	if catalog.LocalID != "local" || len(catalog.Hosts) != 2 {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	if catalog.Hosts[0].ID != "local" || catalog.Hosts[0].BaseURL != "" || !catalog.Hosts[0].Local {
		t.Fatalf("unexpected local host entry: %+v", catalog.Hosts[0])
	}
	if catalog.Hosts[1].ID != "wsl" || catalog.Hosts[1].BaseURL != "/hosts/wsl" || catalog.Hosts[1].Local || !catalog.Hosts[1].Online {
		t.Fatalf("unexpected remote host entry: %+v", catalog.Hosts[1])
	}

	// 2. Primary authentication and Origin checks are enforced on /hosts/{id}/api/*.
	unauthResp, err := http.Get(primary.URL + "/hosts/wsl/api/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without primary token, got %d", unauthResp.StatusCode)
	}
	badOriginResp := doAuthedRequest(t, http.MethodGet, primary.URL+"/hosts/wsl/api/health", primaryToken, "https://evil.example", nil)
	_ = badOriginResp.Body.Close()
	if badOriginResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Origin, got %d", badOriginResp.StatusCode)
	}

	// 3. Authenticated request succeeds through proxy with server-held downstream token.
	healthResp := doAuthedRequest(t, http.MethodGet, primary.URL+"/hosts/wsl/api/health", primaryToken, primary.URL, nil)
	healthBody, _ := io.ReadAll(healthResp.Body)
	_ = healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /hosts/wsl/api/health: status %d body %s", healthResp.StatusCode, healthBody)
	}

	// 4. Primary-only control planes, /local/*, nested /hosts/*, unlisted paths, and unknown hosts return 404.
	for _, blocked := range []string{
		"/hosts/wsl/local/v1/status",
		"/hosts/wsl/local/v1/token",
		"/hosts/wsl/api/auth/status",
		"/hosts/wsl/api/relay/auth/session",
		"/hosts/wsl/api/push",
		"/hosts/wsl/api/hosts",
		"/hosts/wsl/ws/hosts",
		"/hosts/wsl/api/tunnel",
		"/hosts/wsl/api/tunnel/settings",
		"/hosts/wsl/api/tailscale",
		"/hosts/wsl/api/tailscale/settings",
		"/hosts/wsl/api/p2p",
		"/hosts/wsl/api/p2p/settings",
		"/hosts/wsl/api/p2p/signal",
		"/hosts/wsl/api/p2p/ping",
		"/hosts/wsl/api/voice/settings",
		"/hosts/wsl/ws/voice",
		"/hosts/wsl/api/forwards/tickets",
		"/hosts/wsl/api/perf/events",
		"/hosts/wsl/api/unlisted",
		"/hosts/wsl/mcp",
		"/hosts/wsl/hosts/wsl/api/health",
		"/hosts/local/api/health",
		"/hosts/missing/api/health",
	} {
		r := doAuthedRequest(t, http.MethodGet, primary.URL+blocked, primaryToken, primary.URL, nil)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("expected 404 for %s, got %d", blocked, r.StatusCode)
		}
	}

	// Execution-plane endpoints (/api/settings, /api/config, /api/capabilities, /api/terminal/theme) remain proxied.
	for _, allowed := range []string{
		"/hosts/wsl/api/settings",
		"/hosts/wsl/api/config",
		"/hosts/wsl/api/capabilities",
	} {
		r := doAuthedRequest(t, http.MethodGet, primary.URL+allowed, primaryToken, primary.URL, nil)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Errorf("expected 200 for %s, got %d", allowed, r.StatusCode)
		}
	}
	themeResp := doAuthedRequest(t, http.MethodPost, primary.URL+"/hosts/wsl/api/terminal/theme", primaryToken, primary.URL, strings.NewReader(`{"theme":"dark"}`))
	_ = themeResp.Body.Close()
	if themeResp.StatusCode != http.StatusNoContent {
		t.Errorf("expected 204 for POST /hosts/wsl/api/terminal/theme, got %d", themeResp.StatusCode)
	}

	// 5. Proxied WebSocket /hosts/wsl/ws/sessions rewrites subprotocol token to downstream token.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(primary.URL, "http") + "/hosts/wsl/ws/sessions"
	wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": {primary.URL}},
		Subprotocols: []string{"webmux", "webmux.token." + base64.RawURLEncoding.EncodeToString([]byte(primaryToken))},
	})
	if err != nil {
		t.Fatalf("proxied ws dial failed: %v", err)
	}
	_, msg, err := wsConn.Read(ctx)
	_ = wsConn.CloseNow()
	if err != nil {
		t.Fatalf("proxied ws read failed: %v", err)
	}
	var listEv contract.SessionEvent
	if err := json.Unmarshal(msg, &listEv); err != nil || listEv.Type != "snapshot" {
		t.Fatalf("expected snapshot from proxied ws, got %s (err=%v)", msg, err)
	}

	// 6. Live /ws/hosts stream and remote attention push forwarding.
	hostsWSURL := "ws" + strings.TrimPrefix(primary.URL, "http") + "/ws/hosts"
	hostsConn, _, err := websocket.Dial(ctx, hostsWSURL, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Origin": {primary.URL}},
		Subprotocols: []string{"webmux", "webmux.token." + base64.RawURLEncoding.EncodeToString([]byte(primaryToken))},
	})
	if err != nil {
		t.Fatalf("GET /ws/hosts dial failed: %v", err)
	}
	defer func() { _ = hostsConn.CloseNow() }()
	_, firstFrame, err := hostsConn.Read(ctx)
	if err != nil {
		t.Fatalf("GET /ws/hosts snapshot read failed: %v", err)
	}
	var hostSnap contract.HostStreamEvent
	if err := json.Unmarshal(firstFrame, &hostSnap); err != nil || hostSnap.Type != "snapshot" || len(hostSnap.Hosts) != 2 {
		t.Fatalf("unexpected /ws/hosts snapshot: %s (err=%v)", firstFrame, err)
	}

	// Start a session on downstream and raise an attention signal.
	sess, err := downstreamMgr.Create(session.CreateInput{
		Cmd:  []string{"/bin/sh", "-c", "sleep 30"},
		Cwd:  t.TempDir(),
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("downstream create session: %v", err)
	}
	sessID := sess.Info().ID
	if _, err := downstreamMgr.RaiseAttention(sessID, attentionkind.Question, "need review"); err != nil {
		t.Fatalf("raise attention: %v", err)
	}

	waitUntil(t, 5*time.Second, func() bool {
		alertMu.Lock()
		defer alertMu.Unlock()
		for _, a := range alerts {
			if a.HostID == "wsl" && a.SessionID == sessID && a.Message == "need review" {
				return true
			}
		}
		return false
	})

	// /ws/hosts must reflect sessionCount=1 and attentionCount=1 for wsl.
	foundUpdated := false
	for !foundUpdated {
		_, frame, err := hostsConn.Read(ctx)
		if err != nil {
			t.Fatalf("reading /ws/hosts update: %v", err)
		}
		var ev contract.HostStreamEvent
		if err := json.Unmarshal(frame, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == "updated" && ev.Host != nil && ev.Host.ID == "wsl" && ev.Host.SessionCount == 1 && ev.Host.AttentionCount == 1 {
			foundUpdated = true
		}
	}
}

func TestMultiHostPortForwardIsolationAndRewriting(t *testing.T) {
	const primaryToken = "primary-secret"
	const downstreamToken = "downstream-secret"

	// Start a local dev server that downstream forwards.
	devServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.SetCookie(w, &http.Cookie{Name: "app_sid", Value: "xyz", Path: "/"})
			http.Redirect(w, r, "/after", http.StatusFound)
		default:
			w.Header().Set("Access-Control-Allow-Origin", "http://localhost:"+strconv.Itoa(devPort(r)))
			_, _ = w.Write([]byte("hello-from-wsl:" + r.URL.Path))
		}
	}))
	t.Cleanup(devServer.Close)
	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(devServer.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	downstream, _, downstreamFwd, _ := startTestWebMuxInstance(t, downstreamToken, nil, nil)
	if _, err := downstreamFwd.Add(t.Context(), forward.Input{Port: port, Label: "Dev"}); err != nil {
		t.Fatalf("downstream add forward: %v", err)
	}

	primary, _, _, _ := startTestWebMuxInstance(t, primaryToken, []config.HostConfig{{
		ID:       "wsl",
		Name:     "WSL",
		URL:      downstream.URL,
		Token:    downstreamToken,
		Platform: "wsl",
	}}, nil)

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	targetPath := "/hosts/wsl/forward/" + portStr + "/"

	// 1. Unauthenticated HTML navigation redirects to /forward-auth with full host prefix.
	navReq, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath, nil)
	navReq.Header.Set("Accept", "text/html")
	navReq.Header.Set("Sec-Fetch-Mode", "navigate")
	navReq.Header.Set("Sec-Fetch-Site", "same-origin")
	navResp, err := noRedirect.Do(navReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = navResp.Body.Close()
	if navResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 redirect to forward-auth, got %d", navResp.StatusCode)
	}
	wantLoc := "/forward-auth?next=" + url.QueryEscape(targetPath)
	if navResp.Header.Get("Location") != wantLoc {
		t.Fatalf("unexpected Location %q, want %q", navResp.Header.Get("Location"), wantLoc)
	}

	// 2. Obtain a primary ticket and redeem it at /hosts/wsl/forward/_auth.
	ticketResp := doAuthedRequest(t, http.MethodPost, primary.URL+"/api/forwards/tickets", primaryToken, primary.URL, nil)
	var ticket contract.ForwardTicket
	if err := json.NewDecoder(ticketResp.Body).Decode(&ticket); err != nil {
		t.Fatal(err)
	}
	_ = ticketResp.Body.Close()
	if ticketResp.StatusCode != http.StatusCreated || ticket.Code == "" {
		t.Fatalf("ticket request failed: status %d", ticketResp.StatusCode)
	}

	form := url.Values{"code": {ticket.Code}, "next": {targetPath}}
	redeemReq, _ := http.NewRequest(http.MethodPost, primary.URL+"/hosts/wsl/forward/_auth", strings.NewReader(form.Encode()))
	redeemReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	redeemReq.Header.Set("Origin", primary.URL)
	redeemReq.Header.Set("Sec-Fetch-Site", "same-origin")
	redeemResp, err := noRedirect.Do(redeemReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = redeemResp.Body.Close()
	if redeemResp.StatusCode != http.StatusSeeOther || redeemResp.Header.Get("Location") != targetPath {
		t.Fatalf("redeem failed: status %d loc %q", redeemResp.StatusCode, redeemResp.Header.Get("Location"))
	}
	var fwdCookie *http.Cookie
	for _, c := range redeemResp.Cookies() {
		if c.Name == "webmux_forward" {
			fwdCookie = c
		}
	}
	if fwdCookie == nil {
		t.Fatal("missing webmux_forward cookie")
	}
	if fwdCookie.Path != "/hosts/wsl/forward/" {
		t.Fatalf("cookie path = %q, want /hosts/wsl/forward/", fwdCookie.Path)
	}

	// 3. Authenticated request proxies through downstream to devServer.
	req, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath+"hello", nil)
	req.AddCookie(fwdCookie)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "hello-from-wsl:/hello" {
		t.Fatalf("proxied forward failed: status %d body %q", res.StatusCode, body)
	}

	// 4. Location and Set-Cookie Path preserve full /hosts/wsl/forward/{port} prefix.
	redirReq, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath+"redirect", nil)
	redirReq.AddCookie(fwdCookie)
	redirReq.Header.Set("Sec-Fetch-Site", "same-origin")
	redirRes, err := noRedirect.Do(redirReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = redirRes.Body.Close()
	if redirRes.StatusCode != http.StatusFound {
		t.Fatalf("expected 302, got %d", redirRes.StatusCode)
	}
	if got := redirRes.Header.Get("Location"); got != targetPath+"after" {
		t.Fatalf("Location = %q, want %q", got, targetPath+"after")
	}
	var appCookie *http.Cookie
	for _, c := range redirRes.Cookies() {
		if c.Name == "app_sid" {
			appCookie = c
		}
	}
	if appCookie == nil || appCookie.Path != targetPath {
		t.Fatalf("rewritten Set-Cookie = %+v, want Path %q", appCookie, targetPath)
	}
}

func TestMultiHostSecurityHardening(t *testing.T) {
	t.Parallel()

	// Downstream server that inspects inbound cookies, plants forbidden response
	// headers, and returns 401 on /api/health to simulate a rotated remote token.
	var receivedCookie string
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			receivedCookie = r.Header.Get("Cookie")
			w.Header().Set("Set-Cookie", "__Host-webmux-relay=evil; Path=/")
			w.Header().Set("Service-Worker-Allowed", "/")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"authentication required"}`))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer downstream.Close()

	// Allocate an unused loopback port for an unreachable remote host.
	deadListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadListener.Addr().String()
	_ = deadListener.Close()

	hosts := []config.HostConfig{
		{ID: "wsl", Name: "WSL", URL: downstream.URL, Token: "stale-remote-token", Platform: "wsl"},
		{ID: "offline", Name: "Offline", URL: "http://" + deadAddr, Platform: "linux"},
	}

	// Test Passkey-style AuthRequired with empty Config.Token on forward gateway.
	passkeyMgr := session.NewManager(session.Options{})
	defer passkeyMgr.Shutdown(context.Background())
	passkeyFwd := forward.New(forward.Config{ProbeInterval: time.Hour})
	defer passkeyFwd.Close()
	passkeyCfg := config.Config{Listen: "127.0.0.1:0", Token: "", Hosts: hosts}
	passkeyAgg := hostproxy.New(hostproxy.Options{
		Config:       passkeyCfg,
		Manager:      passkeyMgr,
		Forward:      passkeyFwd,
		AuthRequired: func() bool { return true },
	})
	passkeyServer := httptest.NewServer(New(Deps{
		Config:  passkeyCfg,
		Manager: passkeyMgr,
		Hosts:   passkeyAgg,
	}))
	defer passkeyServer.Close()

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// Unauthenticated API/subresource request to remote forward must be 401.
	fwdReq, _ := http.NewRequest(http.MethodGet, passkeyServer.URL+"/hosts/wsl/forward/3000/data.json", nil)
	fwdRes, err := noRedirect.Do(fwdReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = fwdRes.Body.Close()
	if fwdRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Passkey mode unauthenticated remote forward status = %d, want 401", fwdRes.StatusCode)
	}
	// Unauthenticated top-level navigation redirects to /forward-auth.
	navReq, _ := http.NewRequest(http.MethodGet, passkeyServer.URL+"/hosts/wsl/forward/3000/", nil)
	navReq.Header.Set("Accept", "text/html")
	navRes, err := noRedirect.Do(navReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = navRes.Body.Close()
	if navRes.StatusCode != http.StatusSeeOther || !strings.HasPrefix(navRes.Header.Get("Location"), "/forward-auth?") {
		t.Fatalf("Passkey mode unauthenticated nav = %d %q, want 303 /forward-auth", navRes.StatusCode, navRes.Header.Get("Location"))
	}

	// Now test primary API proxy hardening with token auth.
	const primaryToken = "primary-secret"
	primary, _, _, _ := startTestWebMuxInstance(t, primaryToken, hosts, nil)

	// 1. Downstream 401 must map to 502, strip Set-Cookie / Service-Worker-Allowed,
	// and never leak primary-origin cookies downstream.
	apiReq, _ := http.NewRequest(http.MethodGet, primary.URL+"/hosts/wsl/api/health", nil)
	apiReq.Header.Set("Authorization", "Bearer "+primaryToken)
	apiReq.Header.Set("Cookie", "CF_Authorization=primary-secret-cookie")
	apiRes, err := http.DefaultClient.Do(apiReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = apiRes.Body.Close()
	if apiRes.StatusCode != http.StatusBadGateway {
		t.Fatalf("downstream 401 mapped to %d, want 502", apiRes.StatusCode)
	}
	if receivedCookie != "" {
		t.Fatalf("primary cookie leaked downstream: %q", receivedCookie)
	}
	if len(apiRes.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("downstream Set-Cookie leaked to primary: %v", apiRes.Header.Values("Set-Cookie"))
	}
	if swa := apiRes.Header.Get("Service-Worker-Allowed"); swa != "" {
		t.Fatalf("Service-Worker-Allowed leaked: %q", swa)
	}

	// 2. Path traversal (%2f / ..), percent-encoded host prefix, and primary
	// control-plane endpoints return 404 from the proxy (downstream returns 200 OK
	// for any unhandled path, proving the proxy allowlist rejects them before forwarding).
	type blockedProbe struct {
		method string
		path   string
	}
	for _, probe := range []blockedProbe{
		{http.MethodGet, "/hosts/wsl/api/x/..%2fauth/status"},
		{http.MethodGet, "/hosts/wsl/api/..%2fmcp"},
		{http.MethodGet, "/hosts/%77sl/api/health"},
		{http.MethodGet, "/hosts/wsl/api/tunnel"},
		{http.MethodPut, "/hosts/wsl/api/tunnel/settings"},
		{http.MethodGet, "/hosts/wsl/api/tailscale"},
		{http.MethodPut, "/hosts/wsl/api/tailscale/settings"},
		{http.MethodGet, "/hosts/wsl/api/p2p"},
		{http.MethodPost, "/hosts/wsl/api/p2p/signal"},
		{http.MethodGet, "/hosts/wsl/api/voice/settings"},
		{http.MethodGet, "/hosts/wsl/ws/voice"},
		{http.MethodPost, "/hosts/wsl/api/forwards/tickets"},
		{http.MethodPost, "/hosts/wsl/api/perf/events"},
		{http.MethodGet, "/hosts/wsl/api/unlisted"},
	} {
		req, _ := http.NewRequest(probe.method, primary.URL+probe.path, nil)
		req.Header.Set("Authorization", "Bearer "+primaryToken)
		if probe.method != http.MethodGet {
			req.Header.Set("Origin", primary.URL)
		}
		resp, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %s returned %d, want 404", probe.method, probe.path, resp.StatusCode)
		}
	}

	// 3. Unreachable host error in /api/hosts must not expose internal IP/port.
	waitUntil(t, 5*time.Second, func() bool {
		resp := doAuthedRequest(t, http.MethodGet, primary.URL+"/api/hosts", primaryToken, "", nil)
		defer func() { _ = resp.Body.Close() }()
		var list contract.HostListResponse
		if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
			return false
		}
		for _, h := range list.Hosts {
			if h.ID == "offline" && h.Error != "" {
				if strings.Contains(h.Error, "127.0.0.1") || strings.Contains(h.Error, deadAddr) {
					t.Fatalf("safeWatcherError leaked internal address: %q", h.Error)
				}
				return true
			}
		}
		return false
	})
}

func TestMultiHostForwardStreamingAndCookieHardening(t *testing.T) {
	t.Parallel()

	var app401Hits int
	devServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "no flusher", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte("data: hello\n\n"))
			flusher.Flush()
		case "/app-401":
			app401Hits++
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("WWW-Authenticate", `Basic realm="dev"`)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"app unauthorized"}`))
		case "/cookies":
			w.Header().Add("Set-Cookie", "webmux_forward=hijack; Path=/")
			w.Header().Add("Set-Cookie", "__Host-webmux-relay=hijack; Path=/")
			w.Header().Add("Set-Cookie", "dev_sid=ok; Domain=evil.test; Path=/")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer devServer.Close()

	_, devPortStr, err := net.SplitHostPort(strings.TrimPrefix(devServer.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	devPortNum, _ := strconv.Atoi(devPortStr)

	const primaryToken = "primary-secret"
	const remoteToken = "remote-secret"
	remote, _, remoteFwd, _ := startTestWebMuxInstance(t, remoteToken, nil, nil)
	if _, err := remoteFwd.Add(t.Context(), forward.Input{
		Port:    devPortNum,
		Label:   "Dev",
		Options: &forward.Options{Prefix: forward.PrefixStrip, RewriteResponse: false},
	}); err != nil {
		t.Fatal(err)
	}

	primary, _, _, _ := startTestWebMuxInstance(t, primaryToken, []config.HostConfig{{
		ID:       "wsl",
		Name:     "WSL",
		URL:      remote.URL,
		Token:    remoteToken,
		Platform: "wsl",
	}}, nil)

	// Redeem primary forward cookie.
	ticketResp := doAuthedRequest(t, http.MethodPost, primary.URL+"/api/forwards/tickets", primaryToken, primary.URL, nil)
	var ticket contract.ForwardTicket
	if err := json.NewDecoder(ticketResp.Body).Decode(&ticket); err != nil {
		t.Fatal(err)
	}
	_ = ticketResp.Body.Close()

	targetPath := "/hosts/wsl/forward/" + devPortStr + "/"
	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	form := url.Values{"code": {ticket.Code}, "next": {targetPath}}
	redeemReq, _ := http.NewRequest(http.MethodPost, primary.URL+"/hosts/wsl/forward/_auth", strings.NewReader(form.Encode()))
	redeemReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	redeemReq.Header.Set("Origin", primary.URL)
	redeemReq.Header.Set("Sec-Fetch-Site", "same-origin")
	redeemResp, err := noRedirect.Do(redeemReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = redeemResp.Body.Close()
	var fwdCookie *http.Cookie
	for _, c := range redeemResp.Cookies() {
		if c.Name == "webmux_forward" {
			fwdCookie = c
		}
	}
	if fwdCookie == nil {
		t.Fatal("missing webmux_forward cookie")
	}

	// 1. SSE / Flush works through authRetryWriter (Unwrap).
	sseReq, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath+"sse", nil)
	sseReq.AddCookie(fwdCookie)
	sseReq.Header.Set("Sec-Fetch-Site", "same-origin")
	sseRes, err := noRedirect.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	sseBody, _ := io.ReadAll(sseRes.Body)
	_ = sseRes.Body.Close()
	if sseRes.StatusCode != http.StatusOK || !strings.Contains(string(sseBody), "data: hello") {
		t.Fatalf("SSE forward failed: status %d body %q", sseRes.StatusCode, sseBody)
	}

	// 2. App-level 401 (JSON + WWW-Authenticate) must NOT replay GET twice.
	app401Req, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath+"app-401", nil)
	app401Req.AddCookie(fwdCookie)
	app401Req.Header.Set("Sec-Fetch-Site", "same-origin")
	app401Res, err := noRedirect.Do(app401Req)
	if err != nil {
		t.Fatal(err)
	}
	_ = app401Res.Body.Close()
	if app401Res.StatusCode != http.StatusUnauthorized || app401Hits != 1 {
		t.Fatalf("app 401 status=%d hits=%d, want 401 with 1 hit", app401Res.StatusCode, app401Hits)
	}

	// 3. Even when downstream RewriteResponse is false, reserved WebMux cookies
	// are dropped, Domain is cleared, and Path=/ is clamped under targetPath.
	cookieReq, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath+"cookies", nil)
	cookieReq.AddCookie(fwdCookie)
	cookieReq.Header.Set("Sec-Fetch-Site", "same-origin")
	cookieRes, err := noRedirect.Do(cookieReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = cookieRes.Body.Close()
	var devCookie *http.Cookie
	for _, c := range cookieRes.Cookies() {
		if c.Name == "webmux_forward" || c.Name == "__Host-webmux-relay" {
			t.Fatalf("reserved cookie leaked from forwarded app: %+v", c)
		}
		if c.Name == "dev_sid" {
			devCookie = c
		}
	}
	if devCookie == nil || devCookie.Domain != "" || devCookie.Path != targetPath {
		t.Fatalf("dev_sid cookie = %+v, want Domain=\"\" Path=%q", devCookie, targetPath)
	}
}

func TestMultiHostCapabilitiesSummaryAndKeepPrefixForward(t *testing.T) {
	t.Parallel()

	var (
		gotPath       string
		gotFwdPrefix  string
		gotInternalHd string
	)
	devServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotFwdPrefix = r.Header.Get("X-Forwarded-Prefix")
		gotInternalHd = r.Header.Get("X-WebMux-Host-Prefix")
		w.Header().Add("Set-Cookie", "vite_sid=ok; Path=/hosts/wsl/forward/"+strconv.Itoa(devPort(r))+"/")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("keep-ok"))
	}))
	defer devServer.Close()

	_, devPortStr, err := net.SplitHostPort(strings.TrimPrefix(devServer.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	devPortNum, _ := strconv.Atoi(devPortStr)

	const primaryToken = "primary-secret"
	const remoteToken = "remote-secret"
	remote, _, remoteFwd, _ := startTestWebMuxInstance(t, remoteToken, nil, nil)
	if _, err := remoteFwd.Add(t.Context(), forward.Input{
		Port:  devPortNum,
		Label: "Vite",
		Options: &forward.Options{
			Prefix:           forward.PrefixKeep,
			RewriteHost:      true,
			ForwardedHeaders: true,
			RewriteResponse:  true,
		},
	}); err != nil {
		t.Fatal(err)
	}

	primary, _, _, _ := startTestWebMuxInstance(t, primaryToken, []config.HostConfig{{
		ID:       "wsl",
		Name:     "WSL",
		URL:      remote.URL,
		Token:    remoteToken,
		Platform: "wsl",
	}}, nil)

	// 1. Both local and remote hosts report enabled feature capabilities summary.
	waitUntil(t, 5*time.Second, func() bool {
		resp := doAuthedRequest(t, http.MethodGet, primary.URL+"/api/hosts", primaryToken, "", nil)
		defer func() { _ = resp.Body.Close() }()
		var list contract.HostListResponse
		if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
			return false
		}
		if len(list.Hosts) != 2 {
			return false
		}
		localCaps := strings.Join(list.Hosts[0].Capabilities, ",")
		remoteCaps := strings.Join(list.Hosts[1].Capabilities, ",")
		return list.Hosts[1].Online && localCaps == "forward,workspace" && remoteCaps == "forward,workspace"
	})

	// 2. Redeem primary forward cookie and exercise prefix=keep through primary -> downstream -> devServer.
	ticketResp := doAuthedRequest(t, http.MethodPost, primary.URL+"/api/forwards/tickets", primaryToken, primary.URL, nil)
	var ticket contract.ForwardTicket
	if err := json.NewDecoder(ticketResp.Body).Decode(&ticket); err != nil {
		t.Fatal(err)
	}
	_ = ticketResp.Body.Close()

	targetPrefix := "/hosts/wsl/forward/" + devPortStr
	targetPath := targetPrefix + "/"
	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	form := url.Values{"code": {ticket.Code}, "next": {targetPath}}
	redeemReq, _ := http.NewRequest(http.MethodPost, primary.URL+"/hosts/wsl/forward/_auth", strings.NewReader(form.Encode()))
	redeemReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	redeemReq.Header.Set("Origin", primary.URL)
	redeemReq.Header.Set("Sec-Fetch-Site", "same-origin")
	redeemResp, err := noRedirect.Do(redeemReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = redeemResp.Body.Close()
	var fwdCookie *http.Cookie
	for _, c := range redeemResp.Cookies() {
		if c.Name == "webmux_forward" {
			fwdCookie = c
		}
	}
	if fwdCookie == nil {
		t.Fatal("missing webmux_forward cookie")
	}

	req, _ := http.NewRequest(http.MethodGet, primary.URL+targetPath+"assets/app.js", nil)
	req.AddCookie(fwdCookie)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "keep-ok" {
		t.Fatalf("keep-prefix forward status=%d body=%q", res.StatusCode, body)
	}
	if gotPath != targetPath+"assets/app.js" {
		t.Fatalf("devServer path = %q, want %q", gotPath, targetPath+"assets/app.js")
	}
	if gotFwdPrefix != targetPrefix {
		t.Fatalf("X-Forwarded-Prefix = %q, want %q", gotFwdPrefix, targetPrefix)
	}
	if gotInternalHd != "" {
		t.Fatalf("internal X-WebMux-Host-Prefix leaked to devServer: %q", gotInternalHd)
	}
	var viteCookie *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "vite_sid" {
			viteCookie = c
		}
	}
	if viteCookie == nil || viteCookie.Path != targetPath {
		t.Fatalf("vite_sid cookie = %+v, want Path=%q without double prefix", viteCookie, targetPath)
	}

	// 3. Stripped forward where upstream honors X-Forwarded-Prefix must not double-prefix Location.
	stripServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.Header.Get("X-Forwarded-Prefix")+"/login", http.StatusFound)
	}))
	defer stripServer.Close()
	_, stripPortStr, err := net.SplitHostPort(strings.TrimPrefix(stripServer.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	stripPortNum, _ := strconv.Atoi(stripPortStr)
	if _, err := remoteFwd.Add(t.Context(), forward.Input{
		Port:  stripPortNum,
		Label: "Strip",
		Options: &forward.Options{
			Prefix:           forward.PrefixStrip,
			ForwardedHeaders: true,
			RewriteResponse:  true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	stripReq, _ := http.NewRequest(http.MethodGet, primary.URL+"/hosts/wsl/forward/"+stripPortStr+"/admin", nil)
	stripReq.AddCookie(fwdCookie)
	stripReq.Header.Set("Sec-Fetch-Site", "same-origin")
	stripRes, err := noRedirect.Do(stripReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = stripRes.Body.Close()
	wantLoc := "/hosts/wsl/forward/" + stripPortStr + "/login"
	if stripRes.StatusCode != http.StatusFound || stripRes.Header.Get("Location") != wantLoc {
		t.Fatalf("strip redirect honoring X-Forwarded-Prefix = %d %q, want 302 %q", stripRes.StatusCode, stripRes.Header.Get("Location"), wantLoc)
	}
}

func devPort(r *http.Request) int {
	_, p, err := net.SplitHostPort(r.Host)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

func doAuthedRequest(t *testing.T, method, rawURL, token, origin string, body io.Reader) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, body)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}
