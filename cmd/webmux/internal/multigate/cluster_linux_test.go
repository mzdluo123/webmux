//go:build linux

package multigate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
	"golang.org/x/oauth2"
)

func TestClusterCatalogAndRevocation(t *testing.T) {
	var revoked atomic.Bool
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if revoked.Load() {
			_, _ = w.Write([]byte(`{"sub":"subject","preferred_username":"alice","nodes":["2"]}`))
			return
		}
		_, _ = w.Write([]byte(`{"sub":"subject","preferred_username":"alice","nodes":["1"]}`))
	}))
	defer idp.Close()
	p := (&oidc.ProviderConfig{IssuerURL: idp.URL, UserInfoURL: idp.URL}).NewProvider(context.Background())
	login := &OIDCClient{provider: p, httpClient: idp.Client(), base: "/tools", opts: OIDCOptions{PublicOrigin: "https://example.org"}}
	s := &clusterLogin{token: &oauth2.Token{AccessToken: "test"}, actor: verifiedActor{subject: "subject", username: "alice"}, expires: time.Now().Add(time.Hour)}
	site := &clusterSite{
		clusterState: &clusterState{
			cfg: ClusterConfig{ResourceClaim: "nodes"},
			nodes: map[string]*clusterNode{
				"one": {mode: clusterModeMultiUser, resource: "1", grant: "workspace"},
				"two": {mode: clusterModeSingleUser, resource: "2", grant: "workspace"},
			},
		},
		host:     "example.org",
		sessions: map[string]*clusterLogin{"test": s},
		login:    login,
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "https://example.org/tools/"+path, nil)
		r.AddCookie(login.base.Cookie(clusterCookie, "test", 300))
		site.ServeHTTP(w, r)
		return w
	}
	w := get("api/servers")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"slug":"one"`) || !strings.Contains(w.Body.String(), `"mode":"multi-user"`) || strings.Contains(w.Body.String(), `"slug":"two"`) {
		t.Fatal(w.Body.String())
	}
	if get("two/").Code != http.StatusForbidden {
		t.Fatal("direct navigation must use the same permissions")
	}
	revoked.Store(true)
	s.refreshed = time.Time{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go site.watch(ctx, cancel, s, "one", time.Millisecond)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stream still active")
	}
	if get("one/").Code != http.StatusForbidden || !strings.Contains(get("api/servers").Body.String(), `"slug":"two"`) {
		t.Fatal("stale grants")
	}
}

func TestClusterStaticRulesAndAdmin(t *testing.T) {
	labelsPath := filepath.Join(t.TempDir(), "labels.json")
	login := &OIDCClient{base: "/webmux", opts: OIDCOptions{PublicOrigin: "https://example.org"}}
	alice := &clusterLogin{actor: verifiedActor{subject: "sub-alice", username: "alice"}, expires: time.Now().Add(time.Hour)}
	bob := &clusterLogin{actor: verifiedActor{subject: "sub-bob", username: "bob"}, expires: time.Now().Add(time.Hour)}
	site := &clusterSite{
		clusterState: &clusterState{
			cfg: ClusterConfig{Labels: labelsPath},
			nodes: map[string]*clusterNode{
				"one": {mode: clusterModeSingleUser, grant: "workspace"},
				"two": {mode: clusterModeMultiUser, grant: "workspace"},
			},
			rules: map[string]map[string]ClusterRule{
				"sub-alice": {
					"one": {Subject: "sub-alice", Node: "one", Admin: true},
					"two": {Subject: "sub-alice", Node: "two", Admin: false},
				},
			},
			labels: map[string]clusterLabel{},
		},
		host: "example.org",
		sessions: map[string]*clusterLogin{
			"alice": alice,
			"bob":   bob,
		},
		login: login,
	}
	do := func(method, cookieVal, p, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "https://example.org/webmux/"+p, strings.NewReader(body))
		r.AddCookie(login.base.Cookie(clusterCookie, cookieVal, 300))
		if method != http.MethodGet {
			r.Header.Set("Origin", "https://example.org")
			r.Header.Set("Content-Type", "application/json")
		}
		site.ServeHTTP(w, r)
		return w
	}
	w := do(http.MethodGet, "alice", "api/servers", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"admin":true`) || !strings.Contains(w.Body.String(), `"slug":"one"`) || !strings.Contains(w.Body.String(), `"slug":"two"`) {
		t.Fatalf("alice catalog = %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPut, "alice", "api/servers/one", `{"label":"GPU Box","tags":"cuda","description":"shared"}`); w.Code != http.StatusOK {
		t.Fatalf("alice admin label update failed: %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPut, "alice", "api/servers/two", `{"label":"No Admin"}`); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin node, got %d", w.Code)
	}
	if _, err := os.Stat(labelsPath); err != nil {
		t.Fatalf("expected labels file persisted: %v", err)
	}
	if w := do(http.MethodGet, "bob", "one/", ""); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bob on one, got %d", w.Code)
	}
}

func TestClusterNodeRequiresVerifiedPeer(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://example.org/", nil)
	r.Header.Set(identityHeader, "invalid")
	if (&Gateway{}).clusterSession(r, netip.MustParseAddr("192.0.2.1")) != nil {
		t.Fatal("unverified request")
	}
}

type clusterTestCert struct {
	cert    tls.Certificate
	x509    *x509.Certificate
	pemCert []byte
	sha256  [32]byte
}

func newClusterTestCert(t *testing.T, dnsName string, isCA bool, parent *clusterTestCert) clusterTestCert {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: dnsName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  isCA,
		KeyUsage:              x509.KeyUsageDigitalSignature,
	}
	if isCA {
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	} else {
		tmpl.DNSNames = []string{dnsName}
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}
	}
	signerCert := tmpl
	var signerKey any = priv
	if parent != nil {
		signerCert = parent.x509
		signerKey = parent.cert.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signerCert, pub, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return clusterTestCert{
		cert:    tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv},
		x509:    parsed,
		pemCert: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		sha256:  sha256.Sum256(der),
	}
}

func startTestOutboundNode(t *testing.T, ctx context.Context, control multiregistry.WorkerControl, dataURL string, expectWorker, expectGrant string, handler http.Handler) {
	t.Helper()
	conns := make(chan net.Conn)
	ln := &testPipeListener{conns: conns, done: make(chan struct{})}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = ln.Close()
		_ = srv.Close()
	})
	prepare := func(pctx context.Context, s multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
		if pctx.Err() != nil || s.Operation != multiregistry.WorkspaceOperation || s.Worker != expectWorker || s.Principal != expectGrant || s.Identity == nil {
			return nil, multiregistry.ErrAttachment
		}
		return func(sctx context.Context, ws *websocket.Conn) error {
			life, cancel := context.WithCancel(sctx)
			defer cancel()
			workerConn, streamConn := net.Pipe()
			defer func() {
				_ = workerConn.Close()
				_ = streamConn.Close()
			}()
			select {
			case <-ln.done:
				return net.ErrClosed
			case <-life.Done():
				return life.Err()
			case conns <- workerConn:
			}
			tunnel := websocket.NetConn(life, ws, websocket.MessageBinary)
			var wg sync.WaitGroup
			pump := func(dst, src net.Conn) {
				defer wg.Done()
				_, _ = io.Copy(dst, src)
				cancel()
			}
			wg.Add(2)
			go pump(streamConn, tunnel)
			go pump(tunnel, streamConn)
			select {
			case <-ln.done:
			case <-life.Done():
			}
			cancel()
			_ = streamConn.Close()
			_ = ws.CloseNow()
			wg.Wait()
			return life.Err()
		}, nil
	}
	go func() {
		_ = control.RunData(ctx, dataURL, prepare)
	}()
}

type testPipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *testPipeListener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case c := <-l.conns:
		return c, nil
	}
}
func (l *testPipeListener) Close() error { l.once.Do(func() { close(l.done) }); return nil }
func (l *testPipeListener) Addr() net.Addr {
	return &net.UnixAddr{Name: "test-cluster-node", Net: "unix"}
}

func TestClusterWorker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Build CA, server cert, pinned mTLS client cert, and CA-signed mTLS client cert.
	ca := newClusterTestCert(t, "cluster-test-ca", true, nil)
	serverCert := newClusterTestCert(t, "worker.example.test", false, &ca)
	mtlsPinnedCert := newClusterTestCert(t, "mtls-node", false, nil)
	mtlsCACert := newClusterTestCert(t, "ca-node", false, &ca)

	// Build Bearer credential for bearer-node.
	var bearerRaw [32]byte
	if _, err := rand.Read(bearerRaw[:]); err != nil {
		t.Fatal(err)
	}
	bearerToken := base64.RawURLEncoding.EncodeToString(bearerRaw[:])
	bearerDigest := sha256.Sum256(bearerRaw[:])

	caFile := filepath.Join(t.TempDir(), "client-ca.pem")
	if err := os.WriteFile(caFile, ca.pemCert, 0600); err != nil {
		t.Fatal(err)
	}

	nodesCfg := map[string]ClusterNodeConfig{
		"mtls-node": {
			Mode:             clusterModeSingleUser,
			Resource:         "res-mtls",
			Grant:            "workspace",
			ClientCertSHA256: hex.EncodeToString(mtlsPinnedCert.sha256[:]),
		},
		"bearer-node": {
			Mode:             clusterModeMultiUser,
			Resource:         "res-bearer",
			Grant:            "workspace",
			CredentialSHA256: hex.EncodeToString(bearerDigest[:]),
		},
		"ca-node": {
			Mode:          clusterModeSingleUser,
			Resource:      "res-ca",
			Grant:         "workspace",
			ClientCA:      caFile,
			ClientDNSName: "ca-node",
		},
	}

	nodes := make(map[string]*clusterNode, len(nodesCfg))
	enrollments, err := buildClusterEnrollments(nodesCfg, map[string]clusterLabel{}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	fleet, err := multiregistry.NewPrivateFleet("", enrollments)
	if err != nil {
		t.Fatal(err)
	}

	// Verify TunnelTLS uses RequestClientCert when Bearer-only and mTLS nodes coexist,
	// and RequireAnyClientCert when all enrolled nodes require mTLS.
	tunnelTLS := buildClusterTunnelTLS(serverCert.cert, enrollments, false)
	if tunnelTLS.ClientAuth != tls.RequestClientCert {
		t.Fatalf("mixed auth TunnelTLS ClientAuth = %v, want RequestClientCert", tunnelTLS.ClientAuth)
	}
	allMTLSTLS := buildClusterTunnelTLS(serverCert.cert, []multiregistry.Enrollment{enrollments[1], enrollments[2]}, false)
	if allMTLSTLS.ClientAuth != tls.RequireAnyClientCert {
		t.Fatalf("all-mTLS TunnelTLS ClientAuth = %v, want RequireAnyClientCert", allMTLSTLS.ClientAuth)
	}

	prefixes := []webbase.Prefix{"", "/webmux", "/lab/webmux"}
	tunnelHandler := newClusterTunnelHandler(ctx, fleet, buildClusterTunnelRoutes(prefixes))
	tunnelServer := httptest.NewUnstartedServer(tunnelHandler)
	tunnelServer.TLS = tunnelTLS
	tunnelServer.StartTLS()
	defer tunnelServer.Close()

	serverRootCAs := x509.NewCertPool()
	serverRootCAs.AddCert(ca.x509)
	dialAddr := tunnelServer.Listener.Addr().String()

	var observedOrigin atomic.Value
	var observedBase atomic.Value
	workerHandler := func(nodeName string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Errorf("%s received stripped client header", nodeName)
			}
			if orig := r.Header.Get("Origin"); orig != "" {
				observedOrigin.Store(orig)
			}
			observedBase.Store(r.Header.Get(webbase.WorkerHeader))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"node":"` + nodeName + `","path":"` + r.URL.Path + `"}`))
		})
	}

	// Start 3 outbound nodes dialing Coordinator over WSS (zero Coordinator -> Node dialing!).
	mtlsCtrl, mtlsData, err := multiregistry.PrivateNodeEndpointsWithOptions(
		"https://worker.example.test", "/webmux", "mtls-node", "",
		&tls.Config{RootCAs: serverRootCAs, Certificates: []tls.Certificate{mtlsPinnedCert.cert}, MinVersion: tls.VersionTLS12},
		dialAddr,
	)
	if err != nil {
		t.Fatal(err)
	}
	startTestOutboundNode(t, ctx, mtlsCtrl, mtlsData, "mtls-node", "workspace", workerHandler("mtls-node"))

	bearerCtrl, bearerData, err := multiregistry.PrivateNodeEndpointsWithOptions(
		"https://worker.example.test", "/lab/webmux", "bearer-node", bearerToken,
		&tls.Config{RootCAs: serverRootCAs, MinVersion: tls.VersionTLS12},
		dialAddr,
	)
	if err != nil {
		t.Fatal(err)
	}
	startTestOutboundNode(t, ctx, bearerCtrl, bearerData, "bearer-node", "workspace", workerHandler("bearer-node"))

	caCtrl, caData, err := multiregistry.PrivateNodeEndpointsWithOptions(
		"https://worker.example.test", "", "ca-node", "",
		&tls.Config{RootCAs: serverRootCAs, Certificates: []tls.Certificate{mtlsCACert.cert}, MinVersion: tls.VersionTLS12},
		dialAddr,
	)
	if err != nil {
		t.Fatal(err)
	}
	startTestOutboundNode(t, ctx, caCtrl, caData, "ca-node", "workspace", workerHandler("ca-node"))

	// Wait until all 3 nodes are online via outbound WSS.
	deadline := time.Now().Add(5 * time.Second)
	for !fleet.IsOnline("mtls-node") || !fleet.IsOnline("bearer-node") || !fleet.IsOnline("ca-node") {
		if time.Now().After(deadline) {
			t.Fatalf("nodes not online: mtls=%v bearer=%v ca=%v",
				fleet.IsOnline("mtls-node"), fleet.IsOnline("bearer-node"), fleet.IsOnline("ca-node"))
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Set up OIDC UserInfo IdP with revocable ResourceClaim.
	var revoked atomic.Bool
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if revoked.Load() {
			_, _ = w.Write([]byte(`{"sub":"sub-alice","preferred_username":"alice","nodes":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"sub":"sub-alice","preferred_username":"alice","nodes":["res-mtls","res-ca"]}`))
	}))
	defer idp.Close()
	provider := (&oidc.ProviderConfig{IssuerURL: idp.URL, UserInfoURL: idp.URL}).NewProvider(ctx)

	state := &clusterState{
		cfg: ClusterConfig{
			ResourceClaim: "nodes",
			Frontend: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("frontend:" + string(webbase.FromRequest(r)) + ":" + r.URL.Path))
			}),
		},
		fleet:      fleet,
		workerHost: "worker.example.test",
		nodes:      nodes,
		rules: map[string]map[string]ClusterRule{
			"sub-bob": {
				"bearer-node": {Subject: "sub-bob", Node: "bearer-node", Admin: true},
			},
		},
		labels: map[string]clusterLabel{},
	}

	site1Login := &OIDCClient{provider: provider, httpClient: idp.Client(), base: "/webmux", opts: OIDCOptions{PublicOrigin: "https://site1.example.test"}}
	site2Login := &OIDCClient{provider: provider, httpClient: idp.Client(), base: "/lab/webmux", opts: OIDCOptions{PublicOrigin: "https://site2.example.test"}}

	alice := &clusterLogin{
		actor:   verifiedActor{subject: "sub-alice", username: "alice"},
		token:   &oauth2.Token{AccessToken: "alice-tok"},
		expires: time.Now().Add(time.Hour),
		handles: map[string]string{},
	}
	bob := &clusterLogin{
		actor:     verifiedActor{subject: "sub-bob", username: "bob"},
		token:     &oauth2.Token{AccessToken: "bob-tok"},
		refreshed: time.Now(),
		expires:   time.Now().Add(time.Hour),
		handles:   map[string]string{},
	}

	site1 := &clusterSite{
		clusterState: state,
		login:        site1Login,
		host:         "site1.example.test",
		sessions:     map[string]*clusterLogin{"alice": alice, "bob": bob},
	}
	site2 := &clusterSite{
		clusterState: state,
		login:        site2Login,
		host:         "site2.example.test",
		sessions:     map[string]*clusterLogin{"alice": alice, "bob": bob},
	}

	callSite := func(site *clusterSite, method, fullURL, cookieVal, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, fullURL, nil)
		r.RemoteAddr = "127.0.0.1:45678"
		r.Header.Set("X-Forwarded-For", "203.0.113.10")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookieVal != "" {
			r.AddCookie(site.login.base.Cookie(clusterCookie, cookieVal, 300))
		}
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		return w
	}

	// 1. Catalog reports live online state and node mode.
	w := callSite(site1, http.MethodGet, "https://site1.example.test/webmux/api/servers", "alice", "")
	if w.Code != http.StatusOK {
		t.Fatalf("catalog status %d: %s", w.Code, w.Body.String())
	}
	var catalog struct {
		Servers []struct {
			Slug   string `json:"slug"`
			Online bool   `json:"online"`
			Mode   string `json:"mode"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Servers) != 2 || !catalog.Servers[0].Online || !catalog.Servers[1].Online {
		t.Fatalf("unexpected catalog servers: %+v", catalog.Servers)
	}

	// 2. /api/auth/status returns disabled multiUser JSON directly.
	w = callSite(site1, http.MethodGet, "https://site1.example.test/webmux/mtls-node/api/auth/status", "alice", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"state":"disabled","multiUser":true`) {
		t.Fatalf("auth status = %d %s", w.Code, w.Body.String())
	}

	// 3. Embedded frontend served with stripped prefix.
	w = callSite(site1, http.MethodGet, "https://site1.example.test/webmux/mtls-node/", "alice", "")
	if w.Code != http.StatusOK || w.Body.String() != "frontend:/webmux/mtls-node:/" {
		t.Fatalf("frontend = %d %q", w.Code, w.Body.String())
	}

	// 4. Outbound mTLS pinned-cert node handles API request over WSS tunnel.
	w = callSite(site1, http.MethodGet, "https://site1.example.test/webmux/mtls-node/api/health", "alice", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"node":"mtls-node"`) {
		t.Fatalf("mtls-node proxy = %d %s", w.Code, w.Body.String())
	}

	// 5. Outbound CA-verified mTLS node handles API request over WSS tunnel.
	w = callSite(site1, http.MethodGet, "https://site1.example.test/webmux/ca-node/api/health", "alice", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"node":"ca-node"`) {
		t.Fatalf("ca-node proxy = %d %s", w.Code, w.Body.String())
	}

	// 6. Static rule user bob reaches Bearer node on site2 with Origin translation to workerHost!
	w = callSite(site2, http.MethodPost, "https://site2.example.test/lab/webmux/bearer-node/api/sessions", "bob", "https://site2.example.test")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"node":"bearer-node"`) {
		t.Fatalf("bearer-node proxy = %d %s", w.Code, w.Body.String())
	}
	if got := observedOrigin.Load(); got != "https://worker.example.test" {
		t.Fatalf("translated Origin = %v, want https://worker.example.test", got)
	}
	if got := observedBase.Load(); got != "/lab/webmux/bearer-node" {
		t.Fatalf("worker base header = %v, want /lab/webmux/bearer-node", got)
	}

	// 7. Cross-origin POST is rejected with 403.
	if w := callSite(site2, http.MethodPost, "https://site2.example.test/lab/webmux/bearer-node/api/sessions", "bob", "https://evil.example.test"); w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST got %d, want 403", w.Code)
	}

	// 8. Disallowed /local and /api/auth routes are blocked with 404.
	for _, blocked := range []string{"mtls-node/local/v1/token", "mtls-node/api/auth/login"} {
		if w := callSite(site1, http.MethodGet, "https://site1.example.test/webmux/"+blocked, "alice", ""); w.Code != http.StatusNotFound {
			t.Fatalf("blocked route %s got %d, want 404", blocked, w.Code)
		}
	}

	// 9. Static rule user bob cannot access mtls-node (no rule, no OIDC grant).
	if w := callSite(site1, http.MethodGet, "https://site1.example.test/webmux/mtls-node/api/health", "bob", ""); w.Code != http.StatusForbidden {
		t.Fatalf("bob on mtls-node got %d, want 403", w.Code)
	}

	// 10. OIDC ResourceClaim revocation blocks further access for alice.
	revoked.Store(true)
	alice.refreshed = time.Time{}
	if w := callSite(site1, http.MethodGet, "https://site1.example.test/webmux/mtls-node/api/health", "alice", ""); w.Code != http.StatusForbidden {
		t.Fatalf("revoked alice got %d, want 403", w.Code)
	}
}

func TestClusterDualAuthFailover(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ca := newClusterTestCert(t, "dual-ca", true, nil)
	serverCert := newClusterTestCert(t, "tunnel.example.test", false, &ca)
	goodClientCert := newClusterTestCert(t, "dual-node", false, nil)
	badClientCert := newClusterTestCert(t, "wrong-node", false, nil)

	var goodBearerRaw, badBearerRaw [32]byte
	if _, err := rand.Read(goodBearerRaw[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(badBearerRaw[:]); err != nil {
		t.Fatal(err)
	}
	goodBearer := base64.RawURLEncoding.EncodeToString(goodBearerRaw[:])
	badBearer := base64.RawURLEncoding.EncodeToString(badBearerRaw[:])
	goodBearerDigest := sha256.Sum256(goodBearerRaw[:])

	// Reject unknown AuthMode.
	if _, err := buildClusterEnrollments(map[string]ClusterNodeConfig{
		"dual-node": {
			AuthMode:         "invalid",
			CredentialSHA256: hex.EncodeToString(goodBearerDigest[:]),
		},
	}, map[string]clusterLabel{}, map[string]*clusterNode{}); err == nil {
		t.Fatal("expected invalid auth_mode to fail")
	}

	// Verify AuthMode "all" sets RequireAllAuth=true and TunnelTLS RequireAnyClientCert.
	allNodes := map[string]*clusterNode{}
	allEnrollments, err := buildClusterEnrollments(map[string]ClusterNodeConfig{
		"dual-node": {
			AuthMode:         "all",
			CredentialSHA256: hex.EncodeToString(goodBearerDigest[:]),
			ClientCertSHA256: hex.EncodeToString(goodClientCert.sha256[:]),
		},
	}, map[string]clusterLabel{}, allNodes)
	if err != nil {
		t.Fatal(err)
	}
	if !allEnrollments[0].RequireAllAuth {
		t.Fatal("expected RequireAllAuth=true for auth_mode=all")
	}
	if tlsAll := buildClusterTunnelTLS(serverCert.cert, allEnrollments, false); tlsAll.ClientAuth != tls.RequireAnyClientCert {
		t.Fatalf("auth_mode=all TunnelTLS ClientAuth = %v, want RequireAnyClientCert", tlsAll.ClientAuth)
	}

	// Configure dual-node with AuthMode "any" (default): Bearer primary OR mTLS failover.
	nodes := map[string]*clusterNode{}
	enrollments, err := buildClusterEnrollments(map[string]ClusterNodeConfig{
		"dual-node": {
			Mode:             clusterModeSingleUser,
			AuthMode:         "any",
			Grant:            "workspace",
			CredentialSHA256: hex.EncodeToString(goodBearerDigest[:]),
			ClientCertSHA256: hex.EncodeToString(goodClientCert.sha256[:]),
		},
	}, map[string]clusterLabel{}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if enrollments[0].RequireAllAuth {
		t.Fatal("expected RequireAllAuth=false for auth_mode=any")
	}
	tunnelTLS := buildClusterTunnelTLS(serverCert.cert, enrollments, false)
	if tunnelTLS.ClientAuth != tls.RequestClientCert {
		t.Fatalf("dual auth_mode=any TunnelTLS ClientAuth = %v, want RequestClientCert", tunnelTLS.ClientAuth)
	}

	fleet, err := multiregistry.NewPrivateFleet("", enrollments)
	if err != nil {
		t.Fatal(err)
	}
	tunnelServer := httptest.NewUnstartedServer(newClusterTunnelHandler(ctx, fleet, buildClusterTunnelRoutes([]webbase.Prefix{"", "/webmux"})))
	tunnelServer.TLS = tunnelTLS
	tunnelServer.StartTLS()
	defer tunnelServer.Close()

	serverRootCAs := x509.NewCertPool()
	serverRootCAs.AddCert(ca.x509)
	dialAddr := tunnelServer.Listener.Addr().String()

	worker := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok:" + r.URL.Path))
	})

	state := &clusterState{
		fleet:      fleet,
		workerHost: "tunnel.example.test",
		nodes:      nodes,
		rules: map[string]map[string]ClusterRule{
			"sub-alice": {"dual-node": {Subject: "sub-alice", Node: "dual-node"}},
		},
		labels: map[string]clusterLabel{},
	}
	alice := &clusterLogin{actor: verifiedActor{subject: "sub-alice", username: "alice"}, expires: time.Now().Add(time.Hour), handles: map[string]string{}}
	site := &clusterSite{
		clusterState: state,
		login:        &OIDCClient{base: "/webmux", opts: OIDCOptions{PublicOrigin: "https://site.example.test"}},
		host:         "site.example.test",
		sessions:     map[string]*clusterLogin{"alice": alice},
	}
	hitHealth := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "https://site.example.test/webmux/dual-node/api/health", nil)
		r.RemoteAddr = "127.0.0.1:41000"
		r.Header.Set("X-Forwarded-For", "203.0.113.20")
		r.AddCookie(site.login.base.Cookie(clusterCookie, "alice", 300))
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		return w
	}

	// 1. Invalid Bearer token is rejected with 401.
	badBearerClient := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: serverRootCAs, ServerName: "tunnel.example.test", MinVersion: tls.VersionTLS12},
		DialContext: func(dctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(dctx, network, dialAddr)
		},
	}}
	reqBadBearer, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://tunnel.example.test/webmux/__webmux/fleet/control", nil)
	reqBadBearer.Header.Set("X-WebMux-Worker", "dual-node")
	reqBadBearer.Header.Set("Authorization", "Bearer "+badBearer)
	resp, err := badBearerClient.Do(reqBadBearer)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid Bearer got %d, want 401", resp.StatusCode)
	}

	// 2. Invalid client certificate (without Bearer) is rejected with 401.
	badCertClient := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: serverRootCAs, ServerName: "tunnel.example.test", Certificates: []tls.Certificate{badClientCert.cert}, MinVersion: tls.VersionTLS12},
		DialContext: func(dctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(dctx, network, dialAddr)
		},
	}}
	reqBadCert, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://tunnel.example.test/webmux/__webmux/fleet/control", nil)
	reqBadCert.Header.Set("X-WebMux-Worker", "dual-node")
	resp, err = badCertClient.Do(reqBadCert)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid client cert got %d, want 401", resp.StatusCode)
	}

	// 3. Connect via primary Bearer-only (no client cert).
	bearerCtx, cancelBearer := context.WithCancel(ctx)
	bearerCtrl, bearerData, err := multiregistry.PrivateNodeEndpointsWithOptions(
		"https://tunnel.example.test", "/webmux", "dual-node", goodBearer,
		&tls.Config{RootCAs: serverRootCAs, MinVersion: tls.VersionTLS12},
		dialAddr,
	)
	if err != nil {
		t.Fatal(err)
	}
	startTestOutboundNode(t, bearerCtx, bearerCtrl, bearerData, "dual-node", "workspace", worker)

	waitOnline := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for fleet.IsOnline("dual-node") != want {
			if time.Now().After(deadline) {
				t.Fatalf("dual-node online=%v, want %v", fleet.IsOnline("dual-node"), want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitOnline(true)
	if w := hitHealth(); w.Code != http.StatusOK || w.Body.String() != "ok:/api/health" {
		t.Fatalf("bearer primary health = %d %q", w.Code, w.Body.String())
	}

	// 4. Disconnect Bearer primary and wait for node to go offline.
	cancelBearer()
	waitOnline(false)

	// 5. Reconnect via mTLS failover (no Bearer credential, pinned client cert).
	mtlsCtx, cancelMTLS := context.WithCancel(ctx)
	defer cancelMTLS()
	mtlsCtrl, mtlsData, err := multiregistry.PrivateNodeEndpointsWithOptions(
		"https://tunnel.example.test", "", "dual-node", "",
		&tls.Config{RootCAs: serverRootCAs, Certificates: []tls.Certificate{goodClientCert.cert}, MinVersion: tls.VersionTLS12},
		dialAddr,
	)
	if err != nil {
		t.Fatal(err)
	}
	startTestOutboundNode(t, mtlsCtx, mtlsCtrl, mtlsData, "dual-node", "workspace", worker)
	waitOnline(true)
	if w := hitHealth(); w.Code != http.StatusOK || w.Body.String() != "ok:/api/health" {
		t.Fatalf("mTLS failover health = %d %q", w.Code, w.Body.String())
	}
}
