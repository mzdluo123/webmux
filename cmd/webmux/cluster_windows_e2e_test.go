//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-jose/go-jose/v4"
	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/internal/contract"
)

type winMockOIDC struct {
	srv    *httptest.Server
	issuer string
	signer jose.Signer
	pubJWK jose.JSONWebKey
	codes  sync.Map
}

type winOIDCCode struct {
	nonce     string
	challenge string
}

func startWinMockOIDC(t *testing.T, clientID, clientSecret string) *winMockOIDC {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwkPriv := jose.JSONWebKey{Key: rsaKey, KeyID: "win-oidc-k1", Algorithm: string(jose.RS256), Use: "sig"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jwkPriv}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	m := &winMockOIDC{
		signer: signer,
		pubJWK: jwkPriv.Public(),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                m.issuer,
			"authorization_endpoint":                m.issuer + "/auth",
			"token_endpoint":                        m.issuer + "/token",
			"userinfo_endpoint":                     m.issuer + "/userinfo",
			"jwks_uri":                              m.issuer + "/jwks",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{m.pubJWK}})
	})
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		code := "code-" + fmt.Sprintf("%d", time.Now().UnixNano())
		m.codes.Store(code, winOIDCCode{
			nonce:     q.Get("nonce"),
			challenge: q.Get("code_challenge"),
		})
		redir, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect_uri", http.StatusBadRequest)
			return
		}
		rq := redir.Query()
		rq.Set("code", code)
		rq.Set("state", q.Get("state"))
		redir.RawQuery = rq.Encode()
		http.Redirect(w, r, redir.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		u, p, ok := r.BasicAuth()
		if !ok {
			u, p = r.FormValue("client_id"), r.FormValue("client_secret")
		}
		if u != clientID || p != clientSecret {
			http.Error(w, "unauthorized client", http.StatusUnauthorized)
			return
		}
		rawCode, ok := m.codes.LoadAndDelete(r.FormValue("code"))
		if !ok {
			http.Error(w, "invalid code", http.StatusBadRequest)
			return
		}
		rec := rawCode.(winOIDCCode)
		if rec.challenge != "" {
			sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != rec.challenge {
				http.Error(w, "pkce mismatch", http.StatusBadRequest)
				return
			}
		}
		now := time.Now()
		claims := map[string]any{
			"iss":                m.issuer,
			"sub":                "sub-alice",
			"aud":                clientID,
			"exp":                now.Add(time.Hour).Unix(),
			"iat":                now.Unix(),
			"nonce":              rec.nonce,
			"preferred_username": "alice",
		}
		claimsJSON, _ := json.Marshal(claims)
		jws, err := m.signer.Sign(claimsJSON)
		if err != nil {
			http.Error(w, "sign error", http.StatusInternalServerError)
			return
		}
		rawJWT, err := jws.CompactSerialize()
		if err != nil {
			http.Error(w, "serialize error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "acc-alice-1",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     rawJWT,
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":                "sub-alice",
			"preferred_username": "alice",
			"resource_ids":       []string{"res-win-single", "res-win-multi"},
			"resource_admin":     true,
		})
	})

	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	m.srv = srv
	m.issuer = srv.URL
	return m
}

type inProcUnixWinLauncher struct {
	mu       sync.Mutex
	rootDir  string
	origin   *url.URL
	workers  map[string]*inProcUnixWorker
	password string
}

type inProcUnixWorker struct {
	handle winnode.WinWorkerHandle
	cancel context.CancelFunc
	ln     net.Listener
	done   chan error
}

func newInProcUnixWinLauncher(rootDir string, origin *url.URL, password string) *inProcUnixWinLauncher {
	return &inProcUnixWinLauncher{
		rootDir:  rootDir,
		origin:   origin,
		workers:  make(map[string]*inProcUnixWorker),
		password: password,
	}
}

func (l *inProcUnixWinLauncher) AuthenticateAndEnsureWorker(_ context.Context, domain, username, password []byte) (winnode.WinWorkerHandle, error) {
	defer clear(password)
	userStr := strings.TrimSpace(string(username))
	if userStr == "" || string(password) != l.password {
		return winnode.WinWorkerHandle{}, fmt.Errorf("invalid credentials")
	}
	domStr := strings.TrimSpace(string(domain))
	if domStr == "" {
		domStr = "WORKSTATION"
	}
	sid := "S-1-5-21-1000-2000-3000-1001"

	l.mu.Lock()
	defer l.mu.Unlock()
	if existing, ok := l.workers[sid]; ok {
		return existing.handle, nil
	}
	userDir := filepath.Join(l.rootDir, "u1")
	stateDir := filepath.Join(userDir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return winnode.WinWorkerHandle{}, err
	}
	var genRaw [4]byte
	_, _ = rand.Read(genRaw[:])
	gen := hex.EncodeToString(genRaw[:])
	sockPath := filepath.Join(userDir, "w-"+gen+".sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return winnode.WinWorkerHandle{}, err
	}
	wctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveWorkerCommon(wctx, ln, l.origin, stateDir, nil)
	}()
	h := winnode.WinWorkerHandle{
		User:       winnode.WinUserInfo{SID: sid, Domain: domStr, Username: userStr},
		SocketPath: sockPath,
		Generation: gen,
	}
	l.workers[sid] = &inProcUnixWorker{handle: h, cancel: cancel, ln: ln, done: done}
	return h, nil
}

func (l *inProcUnixWinLauncher) VerifyWorker(_ context.Context, sid, gen string) (winnode.WinWorkerHandle, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.workers[sid]
	if !ok || w.handle.Generation != gen {
		return winnode.WinWorkerHandle{}, false
	}
	return w.handle, true
}

func (l *inProcUnixWinLauncher) StopWorker(_ context.Context, sid string) error {
	l.mu.Lock()
	w := l.workers[sid]
	delete(l.workers, sid)
	l.mu.Unlock()
	if w != nil {
		w.cancel()
		_ = w.ln.Close()
		_ = os.Remove(w.handle.SocketPath)
		<-w.done
	}
	return nil
}

func (l *inProcUnixWinLauncher) Shutdown(ctx context.Context) error {
	l.mu.Lock()
	sids := make([]string, 0, len(l.workers))
	for sid := range l.workers {
		sids = append(sids, sid)
	}
	l.mu.Unlock()
	for _, sid := range sids {
		_ = l.StopWorker(ctx, sid)
	}
	return nil
}

func generateWinClusterPKI(t *testing.T, dir string, host string) (caPath, srvCertPath, srvKeyPath, cliCertPath, cliKeyPath, cliSHA256 string, rootPool *x509.CertPool) {
	t.Helper()
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "webmux-win-e2e-ca"},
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
	caPath = filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caPath, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	rootPool = x509.NewCertPool()
	rootPool.AppendCertsFromPEM(caPEM)

	writeLeaf := func(serial int64, name string, dns []string, ips []net.IP, eku x509.ExtKeyUsage) (string, string, [32]byte) {
		k, genErr := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if genErr != nil {
			t.Fatal(genErr)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: name},
			DNSNames:     dns,
			IPAddresses:  ips,
			NotBefore:    now.Add(-time.Hour),
			NotAfter:     now.Add(24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{eku},
		}
		der, createErr := x509.CreateCertificate(rand.Reader, tmpl, caCert, &k.PublicKey, caKey)
		if createErr != nil {
			t.Fatal(createErr)
		}
		keyDER, mErr := x509.MarshalECPrivateKey(k)
		if mErr != nil {
			t.Fatal(mErr)
		}
		cPath := filepath.Join(dir, name+".crt")
		kPath := filepath.Join(dir, name+".key")
		if err := os.WriteFile(cPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(kPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
			t.Fatal(err)
		}
		return cPath, kPath, sha256.Sum256(der)
	}

	srvCertPath, srvKeyPath, _ = writeLeaf(2, "server", []string{host}, []net.IP{net.ParseIP("127.0.0.1")}, x509.ExtKeyUsageServerAuth)
	var cliSum [32]byte
	cliCertPath, cliKeyPath, cliSum = writeLeaf(3, "win-multi", []string{"win-multi"}, nil, x509.ExtKeyUsageClientAuth)
	cliSHA256 = hex.EncodeToString(cliSum[:])
	return
}

type winE2ERoundTripper struct {
	base     http.RoundTripper
	siteHost string
}

func (rt winE2ERoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == rt.siteHost {
		cloned := req.Clone(req.Context())
		cloned.Header.Set("X-Forwarded-For", "203.0.113.42")
		return rt.base.RoundTrip(cloned)
	}
	return rt.base.RoundTrip(req)
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestWindowsClusterEndToEndSingleAndMultiUser(t *testing.T) {
	// Use a short base directory so Windows AF_UNIX socket paths remain well under 108 bytes.
	shortRoot, err := os.MkdirTemp("", "wmce2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortRoot) })

	const (
		oidcClientID     = "webmux-win-cluster"
		oidcClientSecret = "oidc-secret-xyz"
		winTestPassword  = "WinSecret#2027"
	)

	idp := startWinMockOIDC(t, oidcClientID, oidcClientSecret)
	// Trust the mock OIDC IdP TLS certificate in DefaultTransport during this test
	// so go-oidc discovery and UserInfo succeed over HTTPS.
	origDefaultTransport := http.DefaultTransport.(*http.Transport)
	clonedDefault := origDefaultTransport.Clone()
	idpCert, err := x509.ParseCertificate(idp.srv.TLS.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	idpPool := x509.NewCertPool()
	idpPool.AddCert(idpCert)
	clonedDefault.TLSClientConfig = &tls.Config{RootCAs: idpPool, MinVersion: tls.VersionTLS12}
	http.DefaultTransport = clonedDefault
	t.Cleanup(func() { http.DefaultTransport = origDefaultTransport })

	listenAddr := freeLoopbackAddr(t)
	_, port, _ := net.SplitHostPort(listenAddr)
	siteHost := "cluster.win.test:" + port
	siteOrigin := "https://" + siteHost
	caPath, srvCertPath, srvKeyPath, cliCertPath, cliKeyPath, cliSHA256, clusterRootPool := generateWinClusterPKI(t, shortRoot, "cluster.win.test")

	secretPath := filepath.Join(shortRoot, "oidc.secret")
	if err := os.WriteFile(secretPath, []byte(oidcClientSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var singleBearerRaw [32]byte
	if _, err := rand.Read(singleBearerRaw[:]); err != nil {
		t.Fatal(err)
	}
	singleBearerToken := base64.RawURLEncoding.EncodeToString(singleBearerRaw[:])
	singleBearerSum := sha256.Sum256(singleBearerRaw[:])
	singleCredPath := filepath.Join(shortRoot, "single.credential")
	if err := os.WriteFile(singleCredPath, []byte(singleBearerToken+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	labelsPath := filepath.Join(shortRoot, "catalog", "labels.json")
	vaultPath := filepath.Join(shortRoot, "vault", "vault.key")

	ctrlCfg := multigate.ClusterConfig{
		Listen:        listenAddr,
		ListenTLS:     true,
		Issuer:        idp.issuer,
		ClientID:      oidcClientID,
		SecretFile:    secretPath,
		ResourceClaim: "resource_ids",
		AdminClaim:    "resource_admin",
		Certificate:   srvCertPath,
		Key:           srvKeyPath,
		Labels:        labelsPath,
		VaultKeyFile:  vaultPath,
		Sites: []multigate.ClusterSiteConfig{
			{Origin: siteOrigin, BasePath: "/webmux", Provider: "TestSSO", Profile: "/profile"},
		},
		Nodes: map[string]multigate.ClusterNodeConfig{
			"win-single": {
				Platform:         "windows",
				Mode:             "single-user",
				Resource:         "res-win-single",
				Grant:            "workspace",
				CredentialSHA256: hex.EncodeToString(singleBearerSum[:]),
			},
			"win-multi": {
				Platform:         "windows",
				Mode:             "multi-user",
				Resource:         "res-win-multi",
				Grant:            "workspace",
				ClientCertSHA256: cliSHA256,
			},
		},
		Frontend:        http.HandlerFunc(api.ServeFrontend),
		FrontendVersion: api.SetFrontendVersion,
	}

	ctx, cancel := context.WithCancel(context.Background())
	ctrlDone := make(chan error, 1)
	go func() {
		ctrlDone <- multigate.ServeCluster(ctx, ctrlCfg)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-ctrlDone:
			if err != nil {
				t.Errorf("ServeCluster exited with error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("ServeCluster did not shut down in time")
		}
	})

	originURL, err := parseClusterOriginURL(siteOrigin)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Start real Windows single-user node dialing outbound WSS with Bearer credential.
	singleNodeDir := filepath.Join(shortRoot, "node-single")
	if err := os.MkdirAll(singleNodeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	singleCfg := clusterNodeConfig{
		Version:        1,
		Mode:           "single-user",
		ID:             "win-single",
		Origin:         siteOrigin,
		Base:           "/webmux",
		Grant:          "workspace",
		DialAddress:    listenAddr,
		CredentialFile: singleCredPath,
		CAFile:         caPath,
		ServerName:     "cluster.win.test",
		StateDir:       filepath.Join(singleNodeDir, "state"),
	}
	singleTargets, err := loadControllerTargets(singleNodeDir, singleCfg)
	if err != nil {
		t.Fatalf("loadControllerTargets(single): %v", err)
	}
	runSingleTunnel, shutdownSingle, err := buildWinNodeRuntime(filepath.Join(singleNodeDir, "node.json"), singleCfg, singleTargets, originURL)
	if err != nil {
		t.Fatalf("buildWinNodeRuntime(single): %v", err)
	}
	t.Cleanup(shutdownSingle)
	go func() { _ = runSingleTunnel(ctx) }()

	// 2. Start real Windows multi-user node dialing outbound WSS with mTLS client certificate
	// and real Windows AF_UNIX worker transport.
	multiCfg := clusterNodeConfig{
		Version:     1,
		Mode:        "multi-user",
		ID:          "win-multi",
		Origin:      siteOrigin,
		Base:        "/webmux",
		Grant:       "workspace",
		DialAddress: listenAddr,
		TLSCert:     cliCertPath,
		TLSKey:      cliKeyPath,
		CAFile:      caPath,
		ServerName:  "cluster.win.test",
	}
	multiTargets, err := loadControllerTargets(shortRoot, multiCfg)
	if err != nil {
		t.Fatalf("loadControllerTargets(multi): %v", err)
	}
	unixLauncher := newInProcUnixWinLauncher(filepath.Join(shortRoot, "workers"), originURL, winTestPassword)
	t.Cleanup(func() { _ = unixLauncher.Shutdown(context.Background()) })
	multiMgr, err := winnode.NewSessionManager(unixLauncher, originURL)
	if err != nil {
		t.Fatalf("NewSessionManager: %v", err)
	}
	t.Cleanup(multiMgr.Close)
	multiProvider := &winMultiWorkerProvider{cfg: multiCfg, manager: multiMgr}
	go func() {
		_ = multiregistry.RunDataEndpoints(ctx, multiTargets, multiCfg.ControllerStrategy, multiProvider.prepare)
	}()

	// Build browser HTTPS client dialing listenAddr with cookie jar and trusting both cluster CA and OIDC IdP.
	clusterRootPool.AddCert(idpCert)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browserTransport := &http.Transport{
		TLSClientConfig: &tls.Config{
			RootCAs:    clusterRootPool,
			MinVersion: tls.VersionTLS12,
		},
		DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			if addr == siteHost {
				return (&net.Dialer{}).DialContext(dctx, network, listenAddr)
			}
			return (&net.Dialer{}).DialContext(dctx, network, addr)
		},
	}
	t.Cleanup(browserTransport.CloseIdleConnections)
	browser := &http.Client{
		Jar:       jar,
		Transport: winE2ERoundTripper{base: browserTransport, siteHost: siteHost},
		Timeout:   15 * time.Second,
	}

	// Wait for controller listener to come up and complete full OIDC PKCE browser login.
	var catalogHTML string
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, reqErr := browser.Get(siteOrigin + "/webmux/")
		if reqErr == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				catalogHTML = string(body)
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out completing OIDC login on %s/webmux/: last err=%v", siteOrigin, reqErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(catalogHTML, "选择服务器") {
		t.Fatalf("unexpected catalog HTML after OIDC login: %s", catalogHTML)
	}

	// Verify embedded catalog subresources work without external Assets/Nginx.
	for _, sub := range []string{"master.css", "servers.js", "icon.svg"} {
		resp, reqErr := browser.Get(siteOrigin + "/webmux/" + sub)
		if reqErr != nil {
			t.Fatalf("GET %s: %v", sub, reqErr)
		}
		_, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", sub, resp.StatusCode)
		}
	}

	// Wait until both win-single and win-multi report online:true in /webmux/api/servers.
	deadline = time.Now().Add(10 * time.Second)
	for {
		resp, reqErr := browser.Get(siteOrigin + "/webmux/api/servers")
		if reqErr == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			var list struct {
				Admin   bool `json:"admin"`
				Servers []struct {
					Slug   string `json:"slug"`
					Online bool   `json:"online"`
					Mode   string `json:"mode"`
				} `json:"servers"`
			}
			if resp.StatusCode == http.StatusOK && json.Unmarshal(body, &list) == nil && len(list.Servers) == 2 &&
				list.Servers[0].Online && list.Servers[1].Online && list.Admin {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for win-single and win-multi to come online in catalog")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Verify admin label PUT persists protected labels.json on Windows NTFS.
	putReq, _ := http.NewRequest(http.MethodPut, siteOrigin+"/webmux/api/servers/win-single", strings.NewReader(`{"label":"Win Workstation","tags":"conpty","description":"single-user"}`))
	putReq.Header.Set("Origin", siteOrigin)
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := browser.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(putResp.Body)
	_ = putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT catalog label status = %d, want 200", putResp.StatusCode)
	}
	if ok, aclErr := winnode.HasProtectedDACL(labelsPath); aclErr != nil || !ok {
		t.Fatalf("labels.json missing protected DACL: ok=%v err=%v", ok, aclErr)
	}
	if ok, aclErr := winnode.HasProtectedDACL(vaultPath); aclErr != nil || !ok {
		t.Fatalf("vault.key missing protected DACL: ok=%v err=%v", ok, aclErr)
	}

	// Helper to exercise real ConPTY session creation + WebSocket snapshot + teardown on an unlocked node.
	verifyNodeWorkspaceAndConPTY := func(slug string) {
		t.Helper()
		baseURL := siteOrigin + "/webmux/" + slug
		spaResp, reqErr := browser.Get(baseURL + "/")
		if reqErr != nil {
			t.Fatalf("%s GET /: %v", slug, reqErr)
		}
		spaBody, _ := io.ReadAll(spaResp.Body)
		_ = spaResp.Body.Close()
		if spaResp.StatusCode != http.StatusOK || !strings.Contains(string(spaBody), `content="/webmux/`+slug+`"`) {
			t.Fatalf("%s SPA status=%d, expected injected base path /webmux/%s", slug, spaResp.StatusCode, slug)
		}

		workCwd := filepath.Join(shortRoot, "work-"+slug)
		if err := os.MkdirAll(workCwd, 0o700); err != nil {
			t.Fatal(err)
		}
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		createPayload, _ := json.Marshal(contract.CreateSessionRequest{
			ClientRequestID: "e2e-" + slug,
			Cwd:             workCwd,
			Cmd:             []string{comspec, "/Q"},
		})
		cReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/sessions", bytes.NewReader(createPayload))
		cReq.Header.Set("Origin", siteOrigin)
		cReq.Header.Set("Content-Type", "application/json")
		cResp, reqErr := browser.Do(cReq)
		if reqErr != nil {
			t.Fatalf("%s POST /api/sessions: %v", slug, reqErr)
		}
		cBody, _ := io.ReadAll(cResp.Body)
		_ = cResp.Body.Close()
		if cResp.StatusCode != http.StatusCreated {
			t.Fatalf("%s POST /api/sessions status = %d: %s", slug, cResp.StatusCode, cBody)
		}
		var created contract.CreateSessionResult
		if err := json.Unmarshal(cBody, &created); err != nil || created.Session.ID == "" {
			t.Fatalf("%s invalid session result: %v %s", slug, err, cBody)
		}

		// Connect over WSS to /ws/sessions and confirm live session snapshot arrives through tunnel.
		wsURL := "wss://" + siteHost + "/webmux/" + slug + "/ws/sessions"
		wsCtx, wsCancel := context.WithTimeout(ctx, 10*time.Second)
		ws, _, dialErr := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
			HTTPClient:   browser,
			Subprotocols: []string{"webmux"},
			HTTPHeader:   http.Header{"Origin": []string{siteOrigin}},
		})
		if dialErr != nil {
			wsCancel()
			t.Fatalf("%s WSS dial /ws/sessions: %v", slug, dialErr)
		}
		_, snapMsg, readErr := ws.Read(wsCtx)
		_ = ws.CloseNow()
		wsCancel()
		if readErr != nil || !strings.Contains(string(snapMsg), created.Session.ID) {
			t.Fatalf("%s WSS snapshot err=%v body=%s", slug, readErr, snapMsg)
		}

		// Confirm TerminalRoutes security contract blocks raw file read/delete on cluster nodes.
		rawResp, reqErr := browser.Get(baseURL + "/api/sessions/" + created.Session.ID + "/code/file?path=x")
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		_, _ = io.ReadAll(rawResp.Body)
		_ = rawResp.Body.Close()
		if rawResp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s expected 404 on restricted /code/file route, got %d", slug, rawResp.StatusCode)
		}

		// Delete ConPTY session cleanly.
		delReq, _ := http.NewRequest(http.MethodDelete, baseURL+"/api/sessions/"+created.Session.ID, nil)
		delReq.Header.Set("Origin", siteOrigin)
		delResp, reqErr := browser.Do(delReq)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		_, _ = io.ReadAll(delResp.Body)
		_ = delResp.Body.Close()
		if delResp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s DELETE session status = %d, want 204", slug, delResp.StatusCode)
		}
	}

	// 3. Verify single-user Windows node works directly after OIDC login.
	verifyNodeWorkspaceAndConPTY("win-single")

	// 4. Verify multi-user Windows node credential gate, HKDF AES-256-GCM key derivation, unlock, ConPTY, and logout.
	multiBase := siteOrigin + "/webmux/win-multi"
	gateResp, err := browser.Get(multiBase + "/")
	if err != nil {
		t.Fatal(err)
	}
	gateBody, _ := io.ReadAll(gateResp.Body)
	_ = gateResp.Body.Close()
	if gateResp.StatusCode != http.StatusOK || !strings.Contains(string(gateBody), "Windows 凭据验证") {
		t.Fatalf("expected Windows credential unlock gate HTML, got %d: %s", gateResp.StatusCode, gateBody)
	}

	statusResp, err := browser.Get(multiBase + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(statusResp.Body)
	_ = statusResp.Body.Close()
	if statusResp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("locked win-multi /api/auth/status = %d, want 428", statusResp.StatusCode)
	}

	// Fetch HKDF-derived AES-256 key and test AES-256-GCM browser credential encryption round-trip.
	keyResp, err := browser.Get(multiBase + "/__webmux/win-cred-key")
	if err != nil {
		t.Fatal(err)
	}
	keyBody, _ := io.ReadAll(keyResp.Body)
	_ = keyResp.Body.Close()
	if keyResp.StatusCode != http.StatusOK {
		t.Fatalf("win-cred-key status = %d: %s", keyResp.StatusCode, keyBody)
	}
	var credKey struct {
		V    int    `json:"v"`
		Sub  string `json:"sub"`
		Slug string `json:"slug"`
		Key  string `json:"key"`
	}
	if err := json.Unmarshal(keyBody, &credKey); err != nil || credKey.V != 1 || credKey.Sub != "sub-alice" || credKey.Slug != "win-multi" {
		t.Fatalf("unexpected win-cred-key payload: %s", keyBody)
	}
	aesKey, err := base64.StdEncoding.DecodeString(credKey.Key)
	if err != nil || len(aesKey) != 32 {
		t.Fatalf("invalid 32-byte AES key: err=%v len=%d", err, len(aesKey))
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	plainCreds := []byte(`{"domain":"WORKSTATION","username":"alice","password":"` + winTestPassword + `"}`)
	sealed := gcm.Seal(nil, nonce, plainCreds, []byte(credKey.Sub))
	opened, err := gcm.Open(nil, nonce, sealed, []byte(credKey.Sub))
	if err != nil || !bytes.Equal(opened, plainCreds) {
		t.Fatalf("AES-256-GCM credential cache round-trip failed: %v", err)
	}

	// Wrong Windows password returns 401.
	badLoginReq, _ := http.NewRequest(http.MethodPost, multiBase+"/__webmux/win-auth/login", strings.NewReader(`{"domain":"WORKSTATION","username":"alice","password":"wrong"}`))
	badLoginReq.Header.Set("Origin", siteOrigin)
	badLoginReq.Header.Set("Content-Type", "application/json")
	badLoginResp, err := browser.Do(badLoginReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(badLoginResp.Body)
	_ = badLoginResp.Body.Close()
	if badLoginResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong Windows password status = %d, want 401", badLoginResp.StatusCode)
	}

	// Correct Windows password unlocks the session and spawns the isolated AF_UNIX worker.
	goodLoginReq, _ := http.NewRequest(http.MethodPost, multiBase+"/__webmux/win-auth/login", bytes.NewReader(opened))
	goodLoginReq.Header.Set("Origin", siteOrigin)
	goodLoginReq.Header.Set("Content-Type", "application/json")
	goodLoginResp, err := browser.Do(goodLoginReq)
	if err != nil {
		t.Fatal(err)
	}
	goodBody, _ := io.ReadAll(goodLoginResp.Body)
	_ = goodLoginResp.Body.Close()
	if goodLoginResp.StatusCode != http.StatusOK || !strings.Contains(string(goodBody), `"unlocked":true`) {
		t.Fatalf("win-auth login status = %d: %s", goodLoginResp.StatusCode, goodBody)
	}

	// Exercise full SPA + ConPTY + WSS session stream on unlocked multi-user Windows node.
	verifyNodeWorkspaceAndConPTY("win-multi")

	// Logout re-locks the Windows multi-user node.
	logoutReq, _ := http.NewRequest(http.MethodPost, multiBase+"/__webmux/win-auth/logout", nil)
	logoutReq.Header.Set("Origin", siteOrigin)
	logoutResp, err := browser.Do(logoutReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(logoutResp.Body)
	_ = logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("win-auth logout status = %d, want 204", logoutResp.StatusCode)
	}

	relockedResp, err := browser.Get(multiBase + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(relockedResp.Body)
	_ = relockedResp.Body.Close()
	if relockedResp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("after logout /api/auth/status = %d, want 428", relockedResp.StatusCode)
	}
}

func TestWinClusterNoOIDCAndDefaultMultiUserE2E(t *testing.T) {
	shortRoot, err := os.MkdirTemp(os.TempDir(), "wmno*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortRoot) })

	const winTestPassword = "NoOIDC#Win2027"

	listenAddr := freeLoopbackAddr(t)
	_, port, _ := net.SplitHostPort(listenAddr)
	siteHost := "nooidc.win.test:" + port
	siteOrigin := "https://" + siteHost
	caPath, srvCertPath, srvKeyPath, cliCertPath, cliKeyPath, cliSHA256, clusterRootPool := generateWinClusterPKI(t, shortRoot, "nooidc.win.test")

	var singleBearerRaw [32]byte
	if _, err := rand.Read(singleBearerRaw[:]); err != nil {
		t.Fatal(err)
	}
	singleBearerToken := base64.RawURLEncoding.EncodeToString(singleBearerRaw[:])
	singleBearerSum := sha256.Sum256(singleBearerRaw[:])
	singleCredPath := filepath.Join(shortRoot, "single.credential")
	if err := os.WriteFile(singleCredPath, []byte(singleBearerToken+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Controller configuration WITHOUT Issuer / ClientID / SecretFile, and with win-multi omitting Mode (defaults to multi-user).
	ctrlCfg := multigate.ClusterConfig{
		Listen:       listenAddr,
		ListenTLS:    true,
		Certificate:  srvCertPath,
		Key:          srvKeyPath,
		VaultKeyFile: filepath.Join(shortRoot, "vault.key"),
		Sites: []multigate.ClusterSiteConfig{
			{Origin: siteOrigin, BasePath: "/webmux"},
		},
		Nodes: map[string]multigate.ClusterNodeConfig{
			"win-single": {
				Platform:         "windows",
				Mode:             "single-user",
				CredentialSHA256: hex.EncodeToString(singleBearerSum[:]),
			},
			"win-multi": {
				Platform:         "windows",
				ClientCertSHA256: cliSHA256,
			},
		},
		Frontend:        http.HandlerFunc(api.ServeFrontend),
		FrontendVersion: api.SetFrontendVersion,
	}

	ctx, cancel := context.WithCancel(context.Background())
	ctrlDone := make(chan error, 1)
	go func() {
		ctrlDone <- multigate.ServeCluster(ctx, ctrlCfg)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-ctrlDone:
			if err != nil {
				t.Errorf("ServeCluster exited with error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("ServeCluster did not shut down in time")
		}
	})

	originURL, err := parseClusterOriginURL(siteOrigin)
	if err != nil {
		t.Fatal(err)
	}

	singleNodeDir := filepath.Join(shortRoot, "node-single")
	if err := os.MkdirAll(singleNodeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	singleCfg := clusterNodeConfig{
		Version:        1,
		Mode:           "single-user",
		ID:             "win-single",
		Origin:         siteOrigin,
		Base:           "/webmux",
		DialAddress:    listenAddr,
		CredentialFile: singleCredPath,
		CAFile:         caPath,
		ServerName:     "nooidc.win.test",
		StateDir:       filepath.Join(singleNodeDir, "state"),
	}
	singleTargets, err := loadControllerTargets(singleNodeDir, singleCfg)
	if err != nil {
		t.Fatal(err)
	}
	runSingleTunnel, shutdownSingle, err := buildWinNodeRuntime(filepath.Join(singleNodeDir, "node.json"), singleCfg, singleTargets, originURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shutdownSingle)
	go func() { _ = runSingleTunnel(ctx) }()

	// Parse raw JSON omitting "mode" to verify parseWinClusterNode defaults Mode to "multi-user".
	multiRaw, _ := json.Marshal(map[string]any{
		"version":           1,
		"node_id":           "win-multi",
		"controller_origin": siteOrigin,
		"base_path":         "/webmux",
		"dial_address":      listenAddr,
		"tls_cert":          cliCertPath,
		"tls_key":           cliKeyPath,
		"ca_file":           caPath,
		"server_name":       "nooidc.win.test",
	})
	multiCfg, err := parseWinClusterNode(multiRaw)
	if err != nil {
		t.Fatalf("parseWinClusterNode without mode: %v", err)
	}
	if multiCfg.Mode != "multi-user" {
		t.Fatalf("default node mode = %q, want multi-user", multiCfg.Mode)
	}
	multiTargets, err := loadControllerTargets(shortRoot, multiCfg)
	if err != nil {
		t.Fatal(err)
	}
	unixLauncher := newInProcUnixWinLauncher(filepath.Join(shortRoot, "workers"), originURL, winTestPassword)
	t.Cleanup(func() { _ = unixLauncher.Shutdown(context.Background()) })
	multiMgr, err := winnode.NewSessionManager(unixLauncher, originURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(multiMgr.Close)
	multiProvider := &winMultiWorkerProvider{cfg: multiCfg, manager: multiMgr}
	go func() {
		_ = multiregistry.RunDataEndpoints(ctx, multiTargets, multiCfg.ControllerStrategy, multiProvider.prepare)
	}()

	newBrowser := func() *http.Client {
		jar, jErr := cookiejar.New(nil)
		if jErr != nil {
			t.Fatal(jErr)
		}
		tr := &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: clusterRootPool, MinVersion: tls.VersionTLS12},
			DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
				if addr == siteHost {
					return (&net.Dialer{}).DialContext(dctx, network, listenAddr)
				}
				return (&net.Dialer{}).DialContext(dctx, network, addr)
			},
		}
		t.Cleanup(tr.CloseIdleConnections)
		return &http.Client{
			Jar:       jar,
			Transport: winE2ERoundTripper{base: tr, siteHost: siteHost},
			Timeout:   15 * time.Second,
		}
	}
	browserA := newBrowser()
	browserB := newBrowser()

	// Catalog loads directly with 200 OK and mints an opaque local cluster session cookie without any OIDC redirect.
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, reqErr := browserA.Get(siteOrigin + "/webmux/")
		if reqErr == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.Contains(string(body), "选择服务器") {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out loading no-OIDC catalog: %v", reqErr)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Wait for both nodes to report online in /api/servers.
	for {
		resp, reqErr := browserA.Get(siteOrigin + "/webmux/api/servers")
		if reqErr == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK &&
				strings.Count(string(body), `"online":true`) == 2 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for win-single and win-multi to register online")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Single-user node API works directly without OIDC.
	singleStatus, err := browserA.Get(siteOrigin + "/webmux/win-single/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(singleStatus.Body)
	_ = singleStatus.Body.Close()
	if singleStatus.StatusCode != http.StatusOK {
		t.Fatalf("no-OIDC win-single /api/auth/status = %d, want 200", singleStatus.StatusCode)
	}

	// Multi-user node requires Windows credential unlock, derives a "local:<hex>" HKDF vault key, and isolates Browser A from Browser B.
	multiBase := siteOrigin + "/webmux/win-multi"
	keyResp, err := browserA.Get(multiBase + "/__webmux/win-cred-key")
	if err != nil {
		t.Fatal(err)
	}
	keyBody, _ := io.ReadAll(keyResp.Body)
	_ = keyResp.Body.Close()
	if keyResp.StatusCode != http.StatusOK || !strings.Contains(string(keyBody), `"sub":"local:`) {
		t.Fatalf("expected local:<hex> sub in win-cred-key, got %d: %s", keyResp.StatusCode, keyBody)
	}

	loginReq, _ := http.NewRequest(http.MethodPost, multiBase+"/__webmux/win-auth/login",
		strings.NewReader(`{"domain":"WORKSTATION","username":"alice","password":"`+winTestPassword+`"}`))
	loginReq.Header.Set("Origin", siteOrigin)
	loginReq.Header.Set("Content-Type", "application/json")
	loginResp, err := browserA.Do(loginReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(loginResp.Body)
	_ = loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("Browser A win-auth login = %d, want 200", loginResp.StatusCode)
	}

	statusA, err := browserA.Get(multiBase + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(statusA.Body)
	_ = statusA.Body.Close()
	if statusA.StatusCode != http.StatusOK {
		t.Fatalf("unlocked Browser A /api/auth/status = %d, want 200", statusA.StatusCode)
	}

	// Browser B (independent browser cookie) must still be locked (428) on win-multi!
	_, _ = browserB.Get(siteOrigin + "/webmux/")
	statusB, err := browserB.Get(multiBase + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(statusB.Body)
	_ = statusB.Body.Close()
	if statusB.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("isolated Browser B /api/auth/status = %d, want 428", statusB.StatusCode)
	}
}
