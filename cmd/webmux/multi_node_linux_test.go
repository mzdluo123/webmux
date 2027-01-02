//go:build linux

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

const (
	testMultiOrigin = "https://coord.example"
	testMultiIssuer = "https://idp.example"
	testMultiGenA   = "00823456789abcdef0123456789abcde"
	testMultiGenB   = "01823456789abcdef0123456789abcde"
)

type fakeMultiLauncher struct {
	mu     sync.Mutex
	dir    string
	logins int
	stops  int
	status int
	users  map[string]multigate.User
	gens   map[string]string
}

func (f *fakeMultiLauncher) Call(_ context.Context, r multigate.LaunchRequest) (multigate.LaunchReply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[r.Username]
	if !ok {
		return multigate.LaunchReply{Error: "denied"}, nil
	}
	gen := f.gens[r.Username]
	switch r.Op {
	case "login":
		f.logins++
	case "status":
		f.status++
		if r.UID != u.UID || r.Generation != gen {
			return multigate.LaunchReply{Error: "denied"}, nil
		}
	case "stop":
		f.stops++
		if r.UID != u.UID {
			return multigate.LaunchReply{Error: "denied"}, nil
		}
		return multigate.LaunchReply{OK: true}, nil
	default:
		return multigate.LaunchReply{}, errors.New("unknown op")
	}
	return multigate.LaunchReply{
		OK:           true,
		UID:          u.UID,
		GID:          u.GID,
		Username:     u.Name,
		Generation:   gen,
		WorkerSocket: filepath.Join(f.dir, fmt.Sprintf("%d-%s.sock", u.UID, gen)),
	}, nil
}

func newTestMultiGateway(t *testing.T) (*multigate.Gateway, *fakeMultiLauncher) {
	t.Helper()
	workerDir, err := os.MkdirTemp("/tmp", "wm-mnode-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workerDir) })

	launcher := &fakeMultiLauncher{
		dir: workerDir,
		users: map[string]multigate.User{
			"alice":  {UID: 1001, GID: 2001, Name: "alice"},
			"lowuid": {UID: 500, GID: 500, Name: "lowuid"},
			"root":   {UID: 0, GID: 0, Name: "root"},
		},
		gens: map[string]string{
			"alice":  testMultiGenA,
			"lowuid": testMultiGenB,
			"root":   testMultiGenB,
		},
	}

	// Start a fake Unix user worker for alice supporting both HTTP and WebSocket.
	alice := launcher.users["alice"]
	sockPath := filepath.Join(workerDir, fmt.Sprintf("%d-%s.sock", alice.UID, testMultiGenA))
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	workerSrv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Webmux-Uid") != "" {
				t.Error("client credentials leaked to worker")
			}
			switch r.URL.Path {
			case "/api/health":
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"ok":true,"user":"alice"}`)
			case "/ws/sessions":
				ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"webmux"}})
				if err != nil {
					return
				}
				defer func() { _ = ws.CloseNow() }()
				_ = ws.Write(r.Context(), websocket.MessageText, []byte(`{"type":"snapshot","user":"alice"}`))
				typ, msg, err := ws.Read(r.Context())
				if err != nil {
					return
				}
				_ = ws.Write(r.Context(), typ, append([]byte("ack:"), msg...))
			default:
				http.NotFound(w, r)
			}
		}),
	}
	go func() { _ = workerSrv.Serve(ln) }()
	t.Cleanup(func() {
		_ = workerSrv.Close()
		_ = ln.Close()
	})

	resolver, err := buildSubjectBindings(testMultiIssuer, []multiNodeOIDCBinding{
		{Subject: "sub-alice", Claim: "alice", Username: "alice", UID: 1001, GID: 2001},
		{Subject: "sub-lowuid", Claim: "lowuid", Username: "lowuid", UID: 500, GID: 500},
	})
	if err != nil {
		t.Fatal(err)
	}

	gw, err := multigate.New(multigate.Options{
		Origin:          testMultiOrigin,
		BasePath:        "",
		WorkerDir:       workerDir,
		Launcher:        launcher,
		ClusterResolver: resolver,
		ClusterIssuer:   testMultiIssuer,
		MinUID:          1000,
		Permitted:       multigate.TerminalRoutes,
		WorkerDial: func(ctx context.Context, dst string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", dst)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	return gw, launcher
}

func TestMultiNodeConfigValidation(t *testing.T) {
	validPinned := `{
		"version": 1,
		"mode": "multi-user",
		"node_id": "gpu-box",
		"controller_origin": "https://coord.example",
		"launcher_socket": "/run/webmux-multi/launcher.sock",
		"worker_dir": "/run/webmux-multi/workers",
		"admin_socket": "/run/webmux-multi/admin.sock",
		"min_uid": 1000,
		"oidc": {
			"issuer": "https://idp.example/realms/main",
			"subject_bindings": [
				{"sub": "sub-alice", "username_claim": "alice", "linux_username": "alice", "uid": 1001, "gid": 2001}
			]
		}
	}`
	cfg, err := parseClusterNode([]byte(validPinned))
	if err != nil {
		t.Fatalf("valid pinned multi-user config rejected: %v", err)
	}
	if cfg.Grant != "workspace" || cfg.Mode != "multi-user" || cfg.OIDC == nil || len(cfg.OIDC.Bindings) != 1 {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}

	validSSSD := `{
		"version": 1,
		"mode": "multi-user",
		"node_id": "gpu-box",
		"controller_strategy": "failover",
		"controllers": [
			{"controller_origin": "https://primary.example", "base_path": "/lab", "credential_file": "/etc/webmux/primary.cred"},
			{"controller_origin": "https://backup.example", "tls_cert": "/etc/webmux/node.crt", "tls_key": "/etc/webmux/node.key", "ca_file": "/etc/webmux/ca.crt"}
		],
		"launcher_socket": "/run/webmux-multi/launcher.sock",
		"worker_dir": "/run/webmux-multi/workers",
		"oidc": {
			"issuer": "https://idp.example",
			"auto_sssd": {
				"same_name_nss": true,
				"state_file": "/var/lib/webmux-multi/sssd.json",
				"unqualified_names": true
			}
		}
	}`
	cfgSSSD, err := parseClusterNode([]byte(validSSSD))
	if err != nil {
		t.Fatalf("valid SSSD multi-controller config rejected: %v", err)
	}
	if len(cfgSSSD.Controllers) != 2 || cfgSSSD.effectiveWorkerOrigin() != "https://primary.example" {
		t.Fatalf("unexpected SSSD config: %+v", cfgSSSD)
	}

	validNoOIDC := `{
		"version": 1,
		"node_id": "gpu-box",
		"controller_origin": "https://primary.example",
		"launcher_socket": "/run/webmux-multi/launcher.sock",
		"worker_dir": "/run/webmux-multi/workers"
	}`
	cfgNoOIDC, err := parseClusterNode([]byte(validNoOIDC))
	if err != nil {
		t.Fatalf("valid PAM multi-user config without OIDC rejected: %v", err)
	}
	if cfgNoOIDC.Mode != "multi-user" || cfgNoOIDC.OIDC != nil {
		t.Fatalf("unexpected PAM multi-user config: %+v", cfgNoOIDC)
	}

	invalidCases := []string{
		// Single-user fields forbidden in multi-user mode.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","shell":"/bin/sh","launcher_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}]}}`,
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","state_dir":"/var/lib/wm","launcher_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}]}}`,
		// Missing launcher_socket / worker_dir.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}]}}`,
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","launcher_socket":"/run/l.sock","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}]}}`,
		// Non-HTTPS issuer.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","launcher_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"http://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}]}}`,
		// Both subject_bindings and auto_sssd set.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","launcher_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}],"auto_sssd":{"state_file":"/var/lib/s.json","unqualified_names":true}}}`,
		// Neither subject_bindings nor auto_sssd set.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","launcher_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example"}}`,
		// admin_socket colliding with launcher_socket.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","launcher_socket":"/run/l.sock","admin_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s","username_claim":"a","linux_username":"a","uid":1001,"gid":1001}]}}`,
		// Duplicate UID binding.
		`{"version":1,"mode":"multi-user","node_id":"gpu","controller_origin":"https://coord.example","launcher_socket":"/run/l.sock","worker_dir":"/run/w","oidc":{"issuer":"https://idp.example","subject_bindings":[{"sub":"s1","username_claim":"a","linux_username":"a","uid":1001,"gid":1001},{"sub":"s2","username_claim":"b","linux_username":"b","uid":1001,"gid":1002}]}}`,
	}
	for _, raw := range invalidCases {
		if _, err := parseClusterNode([]byte(raw)); err == nil {
			t.Errorf("accepted invalid multi-user config: %s", raw)
		}
	}
}

func TestMultiNodeRefusesRoot(t *testing.T) {
	if os.Getuid() != 0 && os.Geteuid() != 0 {
		t.Skip("not running as root")
	}
	err := runMultiNode(context.Background(), "/nonexistent/node.json", clusterNodeConfig{
		Version: 1, Mode: "multi-user", ID: "gpu-box",
	})
	if err == nil || !strings.Contains(err.Error(), "must not run as root") {
		t.Fatalf("expected root refusal error, got: %v", err)
	}
}

func TestMultiNodeProviderPrepareValidation(t *testing.T) {
	gw, _ := newTestMultiGateway(t)
	p := &multiNodeProvider{
		cfg:     clusterNodeConfig{ID: "gpu-box", Grant: "workspace"},
		gateway: gw,
	}
	validSpec := multiregistry.DataSpec{
		Operation: multiregistry.WorkspaceOperation,
		Worker:    "gpu-box",
		Principal: "workspace",
		SourceIP:  netip.MustParseAddr("198.51.100.10"),
		Identity:  &multiregistry.DataIdentity{Handle: strings.Repeat("a", 43), Subject: "sub-alice", Username: "alice"},
	}
	if _, err := p.prepare(context.Background(), validSpec); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}

	for _, edit := range []func(*multiregistry.DataSpec){
		func(s *multiregistry.DataSpec) { s.Identity = nil },
		func(s *multiregistry.DataSpec) {
			s.Identity = &multiregistry.DataIdentity{Handle: "short", Subject: "sub-alice", Username: "alice"}
		},
		func(s *multiregistry.DataSpec) {
			s.Identity = &multiregistry.DataIdentity{Handle: strings.Repeat("a", 43), Subject: "", Username: "alice"}
		},
		func(s *multiregistry.DataSpec) {
			s.Identity = &multiregistry.DataIdentity{Handle: strings.Repeat("a", 43), Subject: "sub-alice", Username: ""}
		},
		func(s *multiregistry.DataSpec) { s.Operation = "" },
		func(s *multiregistry.DataSpec) { s.Worker = "other" },
		func(s *multiregistry.DataSpec) { s.Principal = "other" },
		func(s *multiregistry.DataSpec) { s.Terminal = "t1" },
		func(s *multiregistry.DataSpec) { s.Offset = 5 },
		func(s *multiregistry.DataSpec) { s.SourceIP = netip.MustParseAddr("127.0.0.1") },
	} {
		bad := validSpec
		edit(&bad)
		if _, err := p.prepare(context.Background(), bad); err == nil {
			t.Errorf("invalid multi-node spec accepted: %+v", bad)
		}
	}
}

func TestMultiNodeOutboundMTLSFailoverAndTunnelEndToEnd(t *testing.T) {
	dir := t.TempDir()
	pki := newTestPKI(t, "coord.example", "gpu-box")
	token, _ := newTestToken(t)

	credPath := filepath.Join(dir, "primary.cred")
	certPath := filepath.Join(dir, "node.crt")
	keyPath := filepath.Join(dir, "node.key")
	caPath := filepath.Join(dir, "ca.crt")
	writeTestFile(t, credPath, []byte(token+"\n"), 0600)
	writeTestFile(t, certPath, pki.clientPEM, 0644)
	writeTestFile(t, keyPath, pki.clientKey, 0600)
	writeTestFile(t, caPath, pki.caPEM, 0644)

	// Closed primary port forces failover to the mTLS secondary controller.
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()

	fleet, err := multiregistry.NewPrivateFleet("/cluster", []multiregistry.Enrollment{{
		Worker:        multiregistry.Worker{ID: "gpu-box", Label: "GPU Box"},
		ClientCA:      pki.caPool,
		ClientDNSName: "gpu-box",
	}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(fleet)
	srv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{pki.serverCert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    pki.caPool,
	}
	srv.StartTLS()
	defer srv.Close()

	gw, launcher := newTestMultiGateway(t)

	cfg := clusterNodeConfig{
		Version:            1,
		Mode:               "multi-user",
		ID:                 "gpu-box",
		Grant:              "workspace",
		ControllerStrategy: "failover",
		Controllers: []controllerEndpointConfig{
			{
				Origin:         testMultiOrigin,
				Base:           "/primary",
				DialAddress:    deadAddr,
				CredentialFile: credPath,
				CAFile:         caPath,
				ServerName:     "coord.example",
			},
			{
				Origin:      testMultiOrigin,
				Base:        "/cluster",
				DialAddress: srv.Listener.Addr().String(),
				TLSCert:     certPath,
				TLSKey:      keyPath,
				CAFile:      caPath,
				ServerName:  "coord.example",
			},
		},
	}
	targets, err := loadControllerTargets(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// ZERO listening TCP port on the multi-user node!
	provider := &multiNodeProvider{cfg: cfg, gateway: gw}
	runErr := make(chan error, 1)
	go func() {
		runErr <- multiregistry.RunDataEndpoints(ctx, targets, cfg.ControllerStrategy, provider.prepare)
	}()

	aliceHandle := strings.Repeat("a", 43)
	openOnce := func(id *multiregistry.DataIdentity) (*multiregistry.DataConn, error) {
		return fleet.OpenWorkspace(ctx, multiregistry.ExistingAccess{
			Session:  "coord-sess-1",
			Lifetime: ctx,
			SourceIP: netip.MustParseAddr("198.51.100.42"),
			Binding:  multiregistry.TerminalBinding{Worker: "gpu-box", Principal: "workspace"},
			Identity: id,
		})
	}
	openFor := func(id *multiregistry.DataIdentity) *multiregistry.DataConn {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			dc, err := openOnce(id)
			if err == nil {
				return dc
			}
			if time.Now().After(deadline) {
				t.Fatalf("failed to open multi-node workspace tunnel: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	httpDoConn := func(dc *multiregistry.DataConn, method, reqPath string) (*http.Response, []byte, error) {
		defer dc.Close()
		client := &http.Client{
			Transport: &http.Transport{
				DisableKeepAlives: true,
				DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
					return websocket.NetConn(c, dc.WS, websocket.MessageBinary), nil
				},
			},
			Timeout: 5 * time.Second,
		}
		req, err := http.NewRequest(method, "http://coord.example"+reqPath, nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Origin", testMultiOrigin)
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, body, nil
	}

	httpDo := func(id *multiregistry.DataIdentity, method, reqPath string) (*http.Response, []byte, error) {
		return httpDoConn(openFor(id), method, reqPath)
	}

	aliceID := &multiregistry.DataIdentity{Handle: aliceHandle, Subject: "sub-alice", Username: "alice"}

	// 1. GET /api/auth/status handled directly by ServeClusterTunnel.
	resp, body, err := httpDo(aliceID, http.MethodGet, "/api/auth/status")
	if err != nil {
		t.Fatalf("GET /api/auth/status: %v", err)
	}
	var authStatus map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &authStatus) != nil || authStatus["multiUser"] != true || authStatus["state"] != "disabled" {
		t.Fatalf("unexpected /api/auth/status: %d %s", resp.StatusCode, body)
	}

	// 2. Blocked routes (/local/*, /api/auth/*) return 404.
	for _, blocked := range []string{"/local/v1/token", "/api/auth/login", "/__webmux/login"} {
		resp, _, err := httpDo(aliceID, http.MethodGet, blocked)
		if err != nil {
			t.Fatalf("GET %s: %v", blocked, err)
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", blocked, resp.StatusCode)
		}
	}

	// 3. GET /api/health proxies through Gateway -> fake Unix worker.
	resp, body, err = httpDo(aliceID, http.MethodGet, "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != `{"ok":true,"user":"alice"}` {
		t.Fatalf("unexpected /api/health: %d %q", resp.StatusCode, body)
	}

	// Session handle was reused across all requests (single launcher login).
	launcher.mu.Lock()
	logins := launcher.logins
	launcher.mu.Unlock()
	if logins != 1 {
		t.Fatalf("expected 1 launcher login across reused handle, got %d", logins)
	}

	// 4. WebSocket /ws/sessions upgrades and round-trips through outbound mTLS tunnel.
	wsDC := openFor(aliceID)
	wsClient := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
				return websocket.NetConn(c, wsDC.WS, websocket.MessageBinary), nil
			},
		},
	}
	wsCtx, wsCancel := context.WithTimeout(ctx, 5*time.Second)
	defer wsCancel()
	ws, _, err := websocket.Dial(wsCtx, "ws://coord.example/ws/sessions", &websocket.DialOptions{
		HTTPClient:   wsClient,
		Subprotocols: []string{"webmux"},
		HTTPHeader:   http.Header{"Origin": []string{testMultiOrigin}},
	})
	if err != nil {
		t.Fatalf("WS /ws/sessions over multi-node tunnel: %v", err)
	}
	_, snap, err := ws.Read(wsCtx)
	if err != nil || string(snap) != `{"type":"snapshot","user":"alice"}` {
		t.Fatalf("unexpected WS snapshot: %q (%v)", snap, err)
	}
	if err := ws.Write(wsCtx, websocket.MessageText, []byte("ping-multi")); err != nil {
		t.Fatal(err)
	}
	_, ack, err := ws.Read(wsCtx)
	_ = ws.CloseNow()
	wsDC.Close()
	if err != nil || string(ack) != "ack:ping-multi" {
		t.Fatalf("unexpected WS ack: %q (%v)", ack, err)
	}

	// 5. Unauthorized subject, low-UID user, and root user are all rejected.
	for _, rejected := range []*multiregistry.DataIdentity{
		{Handle: strings.Repeat("b", 43), Subject: "unknown-sub", Username: "alice"},
		{Handle: strings.Repeat("c", 43), Subject: "sub-lowuid", Username: "lowuid"},
		{Handle: strings.Repeat("d", 43), Subject: "sub-root", Username: "root"},
	} {
		dc, openErr := openOnce(rejected)
		if openErr != nil {
			continue
		}
		if resp, _, err := httpDoConn(dc, http.MethodGet, "/api/health"); err == nil && resp.StatusCode == http.StatusOK {
			t.Errorf("rejected identity %+v unexpectedly succeeded", rejected)
		}
	}
	// Independently confirm ServeClusterTunnel itself rejects root and bad handles.
	c1, c2 := net.Pipe()
	defer func() { _ = c1.Close(); _ = c2.Close() }()
	if err := gw.ServeClusterTunnel(ctx, c1, multigate.ClusterIdentity{Handle: strings.Repeat("d", 43), Subject: "sub-root", Username: "root"}, netip.MustParseAddr("198.51.100.42")); err == nil {
		t.Fatal("ServeClusterTunnel accepted root user")
	}
	if err := gw.ServeClusterTunnel(ctx, c1, multigate.ClusterIdentity{Handle: "short", Subject: "sub-alice", Username: "alice"}, netip.MustParseAddr("198.51.100.42")); err == nil {
		t.Fatal("ServeClusterTunnel accepted invalid handle")
	}

	// 6. Revocation blocks subsequent tunnels for Alice.
	if err := gw.Revoke(ctx, multigate.User{UID: 1001, Name: "alice"}); err != nil {
		t.Fatalf("Revoke alice: %v", err)
	}
	if dc, openErr := openOnce(aliceID); openErr == nil {
		if resp, _, err := httpDoConn(dc, http.MethodGet, "/api/health"); err == nil && resp.StatusCode == http.StatusOK {
			t.Fatal("revoked user still accessed worker")
		}
	}

	cancel()
	select {
	case <-runErr:
	case <-time.After(5 * time.Second):
		t.Fatal("RunDataEndpoints did not exit after cancel")
	}
}
