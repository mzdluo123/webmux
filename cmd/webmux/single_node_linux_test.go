//go:build linux

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

type testPKI struct {
	caCert     *x509.Certificate
	caKey      *ecdsa.PrivateKey
	caPEM      []byte
	caPool     *x509.CertPool
	serverCert tls.Certificate
	clientCert tls.Certificate
	clientPEM  []byte
	clientKey  []byte
}

func newTestPKI(t *testing.T, serverDNS, clientDNS string) *testPKI {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "webmux-test-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to build test CA pool")
	}

	issue := func(serial int64, dns string, ips []net.IP, usage x509.ExtKeyUsage) (tls.Certificate, []byte, []byte) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: dns},
			DNSNames:     []string{dns},
			IPAddresses:  ips,
			NotBefore:    now.Add(-time.Hour),
			NotAfter:     now.Add(24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		keyDER, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			t.Fatal(err)
		}
		return pair, certPEM, keyPEM
	}

	srvCert, _, _ := issue(2, serverDNS, []net.IP{net.ParseIP("127.0.0.1")}, x509.ExtKeyUsageServerAuth)
	cliCert, cliPEM, cliKey := issue(3, clientDNS, nil, x509.ExtKeyUsageClientAuth)
	return &testPKI{
		caCert:     caCert,
		caKey:      caKey,
		caPEM:      caPEM,
		caPool:     pool,
		serverCert: srvCert,
		clientCert: cliCert,
		clientPEM:  cliPEM,
		clientKey:  cliKey,
	}
}

func newTestToken(t *testing.T) (string, [32]byte) {
	t.Helper()
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), sha256.Sum256(raw[:])
}

func writeTestFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestSingleNodeRequiresExplicitModeAndValidConfig(t *testing.T) {
	invalidCases := []string{
		`{"version":1,"mode":"multi-user","mode":"single-user","node_id":"router","controller_origin":"https://coord.example","grant":"admin"}`,
		`{"version":1,"node_id":"router","controller_origin":"https://coord.example","grant":"admin"}`,
		`{"version":2,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","grant":"admin"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","grant":"admin","broker_password":true}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","grant":"../escape"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"http://coord.example"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","tls_cert":"/etc/webmux/cert.pem"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","tls_key":"/etc/webmux/key.pem"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","launcher_socket":"/run/webmux/launcher.sock"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","worker_dir":"/run/webmux/workers"}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","min_uid":1000}`,
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","controller_strategy":"round-robin"}`,
		// Cannot mix top-level controller fields with controllers list.
		`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://a.example","controllers":[{"controller_origin":"https://b.example","credential_file":"/etc/webmux/b.cred"}]}`,
		`{"version":1,"mode":"single-user","node_id":"router","ca_file":"/etc/webmux/ca.pem","controllers":[{"controller_origin":"https://b.example","credential_file":"/etc/webmux/b.cred"}]}`,
		// Controllers entry must specify explicit auth.
		`{"version":1,"mode":"single-user","node_id":"router","controllers":[{"controller_origin":"https://b.example"}]}`,
	}
	for _, raw := range invalidCases {
		if _, err := parseSingleNode([]byte(raw)); err == nil {
			t.Errorf("accepted invalid config: %s", raw)
		}
	}

	// Omitted grant defaults to "workspace".
	cfg, err := parseSingleNode([]byte(`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example"}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Grant != "workspace" {
		t.Fatalf("default grant = %q, want workspace", cfg.Grant)
	}
	if cfg.effectiveWorkerOrigin() != "https://coord.example" {
		t.Fatalf("effectiveWorkerOrigin = %q", cfg.effectiveWorkerOrigin())
	}

	// Explicit grant + worker_origin + shell + state_dir.
	cfg, err = parseSingleNode([]byte(`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","worker_origin":"https://worker.example","grant":"admin","shell":"/bin/sh","state_dir":"/var/lib/webmux"}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Grant != "admin" || cfg.effectiveWorkerOrigin() != "https://worker.example" || cfg.Shell != "/bin/sh" || cfg.StateDir != "/var/lib/webmux" {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}

	// Multi-controller with mixed auth (Bearer on primary, mTLS on secondary).
	multiRaw := `{
		"version": 1,
		"mode": "single-user",
		"node_id": "router",
		"controller_strategy": "failover",
		"controllers": [
			{"controller_origin": "https://primary.example", "base_path": "/lab/webmux", "credential_file": "/etc/webmux/primary.cred"},
			{"controller_origin": "https://backup.example", "base_path": "/webmux", "tls_cert": "/etc/webmux/node.crt", "tls_key": "/etc/webmux/node.key", "ca_file": "/etc/webmux/ca.crt"}
		]
	}`
	multiCfg, err := parseSingleNode([]byte(multiRaw))
	if err != nil {
		t.Fatalf("valid multi-controller config rejected: %v", err)
	}
	if len(multiCfg.Controllers) != 2 || multiCfg.effectiveWorkerOrigin() != "https://primary.example" {
		t.Fatalf("unexpected multi-controller config: %+v", multiCfg)
	}
}

func TestSingleWorkerProviderPrepareValidation(t *testing.T) {
	cfg, err := parseSingleNode([]byte(`{"version":1,"mode":"single-user","node_id":"router","controller_origin":"https://coord.example","grant":"admin"}`))
	if err != nil {
		t.Fatal(err)
	}
	provider := singleWorkerProvider{cfg: cfg}
	spec := multiregistry.DataSpec{
		Operation: multiregistry.WorkspaceOperation,
		Worker:    "router",
		Principal: "admin",
		SourceIP:  netip.MustParseAddr("192.0.2.1"),
		Identity:  &multiregistry.DataIdentity{Handle: strings.Repeat("a", 43), Subject: "sub-1", Username: "alice"},
	}
	if _, err := provider.prepare(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*multiregistry.DataSpec){
		func(s *multiregistry.DataSpec) { s.Operation = "" },
		func(s *multiregistry.DataSpec) { s.Worker = "other" },
		func(s *multiregistry.DataSpec) { s.Principal = "other" },
		func(s *multiregistry.DataSpec) { s.Offset = 1 },
		func(s *multiregistry.DataSpec) { s.Terminal = "term-1" },
		func(s *multiregistry.DataSpec) { s.RunGeneration = "gen-1" },
		func(s *multiregistry.DataSpec) { s.SourceIP = netip.MustParseAddr("127.0.0.1") },
	} {
		bad := spec
		edit(&bad)
		if _, err := provider.prepare(context.Background(), bad); err == nil {
			t.Errorf("invalid workspace spec accepted: %+v", bad)
		}
	}
}

func TestLoadNodeAuthModesAndFileSecurity(t *testing.T) {
	dir := t.TempDir()
	pki := newTestPKI(t, "coord.example", "router")
	token, _ := newTestToken(t)

	defaultCred := filepath.Join(dir, "node.credential")
	explicitCred := filepath.Join(dir, "explicit.credential")
	certPath := filepath.Join(dir, "client.crt")
	keyPath := filepath.Join(dir, "client.key")
	caPath := filepath.Join(dir, "ca.crt")
	badKeyPath := filepath.Join(dir, "world.key")
	symlinkKeyPath := filepath.Join(dir, "link.key")

	writeTestFile(t, defaultCred, []byte(token+"\n"), 0600)
	writeTestFile(t, explicitCred, []byte(token+"\n"), 0600)
	writeTestFile(t, certPath, pki.clientPEM, 0644)
	writeTestFile(t, keyPath, pki.clientKey, 0600)
	writeTestFile(t, caPath, pki.caPEM, 0644)
	writeTestFile(t, badKeyPath, pki.clientKey, 0644)
	if err := os.Symlink(keyPath, symlinkKeyPath); err != nil {
		t.Fatal(err)
	}

	// 1. Bearer-only via default node.credential + custom CA/ServerName.
	cfgBearer := clusterNodeConfig{
		Version: 1, Mode: "single-user", ID: "router",
		Origin: "https://coord.example", CAFile: caPath, ServerName: "coord.example",
	}
	targets, err := loadControllerTargets(dir, cfgBearer)
	if err != nil {
		t.Fatalf("bearer default auth failed: %v", err)
	}
	if len(targets) != 1 || targets[0].Control.Credential != token || targets[0].Control.TLSConfig == nil || targets[0].Control.TLSConfig.RootCAs == nil || targets[0].Control.TLSConfig.ServerName != "coord.example" {
		t.Fatalf("unexpected bearer target: %+v", targets[0].Control)
	}

	// 2. mTLS-only (no credential_file; must NOT require node.credential).
	emptyDir := t.TempDir()
	cfgMTLS := clusterNodeConfig{
		Version: 1, Mode: "single-user", ID: "router",
		Origin: "https://coord.example", TLSCert: certPath, TLSKey: keyPath, CAFile: caPath,
	}
	targets, err = loadControllerTargets(emptyDir, cfgMTLS)
	if err != nil {
		t.Fatalf("mTLS-only auth failed: %v", err)
	}
	if targets[0].Control.Credential != "" || targets[0].Control.TLSConfig == nil || len(targets[0].Control.TLSConfig.Certificates) != 1 {
		t.Fatalf("unexpected mTLS target: %+v", targets[0].Control)
	}

	// 3. Dual auth (mTLS + explicit Bearer).
	cfgDual := cfgMTLS
	cfgDual.CredentialFile = explicitCred
	targets, err = loadControllerTargets(emptyDir, cfgDual)
	if err != nil {
		t.Fatalf("dual auth failed: %v", err)
	}
	if targets[0].Control.Credential != token || len(targets[0].Control.TLSConfig.Certificates) != 1 {
		t.Fatalf("unexpected dual target: %+v", targets[0].Control)
	}

	// 4. Reject world-readable private key and symlinked key.
	for _, k := range []string{badKeyPath, symlinkKeyPath} {
		bad := cfgMTLS
		bad.TLSKey = k
		if _, err := loadControllerTargets(emptyDir, bad); err == nil {
			t.Errorf("accepted unsafe tls_key %s", k)
		}
	}

	// 5. Multi-controller mixed auth (endpoint 0 Bearer, endpoint 1 mTLS).
	cfgMixed := clusterNodeConfig{
		Version: 1, Mode: "single-user", ID: "router",
		ControllerStrategy: "failover",
		Controllers: []controllerEndpointConfig{
			{Origin: "https://primary.example", Base: "/lab/webmux", CredentialFile: explicitCred, CAFile: caPath},
			{Origin: "https://backup.example", Base: "/webmux", TLSCert: certPath, TLSKey: keyPath, CAFile: caPath},
		},
	}
	targets, err = loadControllerTargets(emptyDir, cfgMixed)
	if err != nil {
		t.Fatalf("mixed multi-controller load failed: %v", err)
	}
	if len(targets) != 2 {
		t.Fatalf("got %d targets, want 2", len(targets))
	}
	if targets[0].Control.Credential != token || len(targets[0].Control.TLSConfig.Certificates) != 0 {
		t.Fatalf("target 0 should be Bearer-only: %+v", targets[0].Control)
	}
	if targets[1].Control.Credential != "" || len(targets[1].Control.TLSConfig.Certificates) != 1 {
		t.Fatalf("target 1 should be mTLS-only: %+v", targets[1].Control)
	}
}

func TestSingleNodeMTLSAndFailoverEndToEnd(t *testing.T) {
	dir := t.TempDir()
	pki := newTestPKI(t, "coord.example", "router")
	token, _ := newTestToken(t)

	credPath := filepath.Join(dir, "primary.cred")
	certPath := filepath.Join(dir, "node.crt")
	keyPath := filepath.Join(dir, "node.key")
	caPath := filepath.Join(dir, "ca.crt")
	writeTestFile(t, credPath, []byte(token+"\n"), 0600)
	writeTestFile(t, certPath, pki.clientPEM, 0644)
	writeTestFile(t, keyPath, pki.clientKey, 0600)
	writeTestFile(t, caPath, pki.caPEM, 0644)

	// Reserve a closed port so primary endpoint fails fast and triggers failover.
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()

	// Secondary controller accepts mTLS ONLY (no Bearer credential enrolled).
	fleet, err := multiregistry.NewPrivateFleet("/webmux", []multiregistry.Enrollment{{
		Worker:        multiregistry.Worker{ID: "router", Label: "Router"},
		ClientCA:      pki.caPool,
		ClientDNSName: "router",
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

	cfg := clusterNodeConfig{
		Version:            1,
		Mode:               "single-user",
		ID:                 "router",
		Grant:              "workspace",
		ControllerStrategy: "failover",
		Controllers: []controllerEndpointConfig{
			{
				Origin:         "https://coord.example",
				Base:           "/lab/webmux",
				DialAddress:    deadAddr,
				CredentialFile: credPath,
				CAFile:         caPath,
				ServerName:     "coord.example",
			},
			{
				Origin:      "https://coord.example",
				Base:        "/webmux",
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

	// In-process worker served solely over singleWorkerProvider (ZERO listening ports).
	provider := &singleWorkerProvider{cfg: cfg, conns: make(chan net.Conn), done: make(chan struct{})}
	defer func() { _ = provider.Close() }()

	workerSrv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/health" {
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"ok":true,"node":"router"}`)
				return
			}
			if r.URL.Path == "/ws/echo" {
				ws, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = ws.CloseNow() }()
				typ, msg, err := ws.Read(r.Context())
				if err != nil {
					return
				}
				_ = ws.Write(r.Context(), typ, append([]byte("echo:"), msg...))
				return
			}
			http.NotFound(w, r)
		}),
	}
	go func() { _ = workerSrv.Serve(provider) }()
	defer func() { _ = workerSrv.Close() }()

	runErr := make(chan error, 1)
	go func() {
		runErr <- multiregistry.RunDataEndpoints(ctx, targets, cfg.ControllerStrategy, provider.prepare)
	}()

	openTunnel := func() *multiregistry.DataConn {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			dc, err := fleet.OpenWorkspace(ctx, multiregistry.ExistingAccess{
				Session:  "sess-1",
				Lifetime: ctx,
				SourceIP: netip.MustParseAddr("192.0.2.10"),
				Binding:  multiregistry.TerminalBinding{Worker: "router", Principal: "workspace"},
				Identity: &multiregistry.DataIdentity{Handle: strings.Repeat("h", 43), Subject: "alice-sub", Username: "alice"},
			})
			if err == nil {
				return dc
			}
			if time.Now().After(deadline) {
				t.Fatalf("node did not fail over to mTLS controller in time: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// 1. HTTP GET /api/health over the outbound mTLS tunnel.
	dc := openTunnel()
	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
				return websocket.NetConn(c, dc.WS, websocket.MessageBinary), nil
			},
		},
		Timeout: 5 * time.Second,
	}
	resp, err := client.Get("http://coord.example/api/health")
	if err != nil {
		t.Fatalf("GET /api/health over failover mTLS tunnel: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	dc.Close()
	if resp.StatusCode != http.StatusOK || string(body) != `{"ok":true,"node":"router"}` {
		t.Fatalf("unexpected health response: %d %q", resp.StatusCode, body)
	}

	// 2. WebSocket round-trip over the outbound mTLS tunnel.
	wsDC := openTunnel()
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
	ws, _, err := websocket.Dial(wsCtx, "ws://coord.example/ws/echo", &websocket.DialOptions{HTTPClient: wsClient})
	if err != nil {
		t.Fatalf("WS dial over failover mTLS tunnel: %v", err)
	}
	if err := ws.Write(wsCtx, websocket.MessageText, []byte("hello-nat")); err != nil {
		t.Fatal(err)
	}
	_, reply, err := ws.Read(wsCtx)
	_ = ws.CloseNow()
	wsDC.Close()
	if err != nil || string(reply) != "echo:hello-nat" {
		t.Fatalf("unexpected WS reply: %q (%v)", reply, err)
	}

	cancel()
	select {
	case <-runErr:
	case <-time.After(5 * time.Second):
		t.Fatal("RunDataEndpoints did not exit after cancel")
	}
}
