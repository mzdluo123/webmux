package multiregistry

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newTestCA(t *testing.T, cn string) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          randomSerial(t),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{cert: cert, key: key, pool: pool}
}

func randomSerial(t *testing.T) *big.Int {
	t.Helper()
	limit := new(big.Int).Lsh(big.NewInt(1), 120)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		t.Fatal(err)
	}
	return n.Add(n, big.NewInt(1))
}

type leafOptions struct {
	cn        string
	dnsNames  []string
	ips       []net.IP
	notBefore time.Time
	notAfter  time.Time
	eku       []x509.ExtKeyUsage
}

func (ca *testCA) issueLeaf(t *testing.T, opt leafOptions) (tls.Certificate, *x509.Certificate, [32]byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	notBefore := opt.notBefore
	if notBefore.IsZero() {
		notBefore = now.Add(-time.Hour)
	}
	notAfter := opt.notAfter
	if notAfter.IsZero() {
		notAfter = now.Add(24 * time.Hour)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          randomSerial(t),
		Subject:               pkix.Name{CommonName: opt.cn},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           opt.eku,
		DNSNames:              opt.dnsNames,
		IPAddresses:           opt.ips,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	tlsCert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
		Leaf:        cert,
	}
	return tlsCert, cert, sha256.Sum256(der)
}

func newMTLSServer(t *testing.T, handler http.Handler, serverCert tls.Certificate) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequestClientCert,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func doTLSRequest(t *testing.T, urlStr string, tlsCfg *tls.Config, workerID, authHeader string) int {
	t.Helper()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = tlsCfg
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if workerID != "" {
		req.Header.Set("X-WebMux-Worker", workerID)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func waitForOnline(t *testing.T, fleet *PrivateFleet, id string, want bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for fleet.IsOnline(id) != want {
		select {
		case <-fleet.control.Changes():
		case <-deadline:
			t.Fatalf("timed out waiting for node %q online=%v (got %v)", id, want, fleet.IsOnline(id))
		}
	}
}

func TestEnrollmentValidation(t *testing.T) {
	ca := newTestCA(t, "test-ca")
	_, digest := dataCred('E')
	_, _, certSum := ca.issueLeaf(t, leafOptions{cn: "node-a", eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})

	if _, err := NewEndpoint([]Enrollment{{Worker: Worker{ID: "node-a", Label: "A"}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for enrollment with no auth, got %v", err)
	}
	if _, err := NewEndpoint([]Enrollment{
		{Worker: Worker{ID: "node-a", Label: "A"}, ControlDigest: digest},
		{Worker: Worker{ID: "node-b", Label: "B"}, ControlDigest: digest},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for duplicate ControlDigest, got %v", err)
	}
	if _, err := NewEndpoint([]Enrollment{
		{Worker: Worker{ID: "node-a", Label: "A"}, ClientCertSHA256: certSum},
		{Worker: Worker{ID: "node-b", Label: "B"}, ClientCertSHA256: certSum},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for duplicate ClientCertSHA256, got %v", err)
	}
	_, _, certSumB := ca.issueLeaf(t, leafOptions{cn: "node-b", eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	if _, err := NewEndpoint([]Enrollment{
		{Worker: Worker{ID: "node-a", Label: "A"}, ClientCertSHA256: certSum},
		{Worker: Worker{ID: "node-b", Label: "B"}, ClientCertSHA256: certSumB},
		{Worker: Worker{ID: "node-c", Label: "C"}, ClientCA: ca.pool},
		{Worker: Worker{ID: "node-d", Label: "D"}, ClientCA: ca.pool, ClientDNSName: "d.cluster.test"},
	}); err != nil {
		t.Fatalf("expected valid mixed mTLS enrollments, got %v", err)
	}
}

func TestWorkerControlValidation(t *testing.T) {
	ca := newTestCA(t, "wc-ca")
	clientCert, _, _ := ca.issueLeaf(t, leafOptions{cn: "node-a", eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	secret, _ := dataCred('K')

	cases := []struct {
		name string
		w    WorkerControl
		ok   bool
	}{
		{
			name: "no auth",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a"},
			ok:   false,
		},
		{
			name: "bad credential",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a", Credential: "short"},
			ok:   false,
		},
		{
			name: "valid bearer",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a", Credential: secret},
			ok:   true,
		},
		{
			name: "valid cert only",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a", TLSConfig: &tls.Config{Certificates: []tls.Certificate{clientCert}}},
			ok:   true,
		},
		{
			name: "valid GetClientCertificate only",
			w: WorkerControl{
				URL: "wss://coord.test/c",
				ID:  "node-a",
				TLSConfig: &tls.Config{
					GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &clientCert, nil },
				},
			},
			ok: true,
		},
		{
			name: "bad dial address missing port",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a", Credential: secret, DialAddress: "127.0.0.1"},
			ok:   false,
		},
		{
			name: "bad dial address empty host",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a", Credential: secret, DialAddress: ":7681"},
			ok:   false,
		},
		{
			name: "valid dial address",
			w:    WorkerControl{URL: "wss://coord.test/c", ID: "node-a", Credential: secret, DialAddress: "127.0.0.1:7681"},
			ok:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.w.validate()
			if tc.ok && err != nil {
				t.Fatalf("expected valid, got %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected invalid, got nil")
			}
		})
	}
}

func TestPinnedClientCertMTLS(t *testing.T) {
	serverCA := newTestCA(t, "server-ca")
	clientCA := newTestCA(t, "client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	goodCert, _, goodSum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-pinned",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	wrongCert, _, _ := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-pinned",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	expiredCert, _, expiredSum := clientCA.issueLeaf(t, leafOptions{
		cn:        "node-expired",
		notBefore: time.Now().Add(-2 * time.Hour),
		notAfter:  time.Now().Add(-time.Minute),
		eku:       []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	serverOnlyCert, _, serverOnlySum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-bad-eku",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})

	fleet, err := NewPrivateFleet("/fleet", []Enrollment{
		{Worker: Worker{ID: "node-pinned", Label: "Pinned"}, ClientCertSHA256: goodSum},
		{Worker: Worker{ID: "node-expired", Label: "Expired"}, ClientCertSHA256: expiredSum},
		{Worker: Worker{ID: "node-bad-eku", Label: "BadEKU"}, ClientCertSHA256: serverOnlySum},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := newMTLSServer(t, fleet, serverCert)
	controlURL := srv.URL + "/fleet" + controlRoute
	dataURL := srv.URL + "/fleet" + nodeDataRoute

	secret, _ := dataCred('X')

	// Wrong cert rejected on both control and data endpoints.
	for _, u := range []string{controlURL, dataURL} {
		code := doTLSRequest(t, u, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{wrongCert}}, "node-pinned", "")
		if code != http.StatusUnauthorized {
			t.Fatalf("wrong cert on %s: got %d, want 401", u, code)
		}
		// Missing cert rejected.
		code = doTLSRequest(t, u, &tls.Config{RootCAs: serverCA.pool}, "node-pinned", "")
		if code != http.StatusUnauthorized {
			t.Fatalf("missing cert on %s: got %d, want 401", u, code)
		}
		// Expired cert rejected even when pinned SHA-256 matches.
		code = doTLSRequest(t, u, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{expiredCert}}, "node-expired", "")
		if code != http.StatusUnauthorized {
			t.Fatalf("expired cert on %s: got %d, want 401", u, code)
		}
		// Server-auth-only EKU rejected even when pinned SHA-256 matches.
		code = doTLSRequest(t, u, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{serverOnlyCert}}, "node-bad-eku", "")
		if code != http.StatusUnauthorized {
			t.Fatalf("wrong EKU cert on %s: got %d, want 401", u, code)
		}
		// Unexpected Authorization header rejected on mTLS-only node.
		code = doTLSRequest(t, u, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{goodCert}}, "node-pinned", "Bearer "+secret)
		if code != http.StatusUnauthorized {
			t.Fatalf("unexpected Authorization header on %s: got %d, want 401", u, code)
		}
	}

	// Valid pinned mTLS-only node connects and serves data.
	ctl, dataWS, err := PrivateNodeEndpointsWithOptions(srv.URL, "/fleet", "node-pinned", "", &tls.Config{
		RootCAs:      serverCA.pool,
		Certificates: []tls.Certificate{goodCert},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- ctl.RunData(ctx, dataWS, func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, ws *websocket.Conn) error {
				return ws.Write(ctx, websocket.MessageText, []byte("pinned-ok:"+s.Principal))
			}, nil
		})
	}()
	waitForOnline(t, fleet, "node-pinned", true)
	if fleet.IsOnline("node-expired") {
		t.Fatal("unrelated node reported online")
	}

	life, stopLife := context.WithCancel(ctx)
	defer stopLife()
	conn, err := fleet.OpenWorkspace(ctx, ExistingAccess{
		Session:  "sess-1",
		Lifetime: life,
		Binding:  TerminalBinding{Worker: "node-pinned", Principal: "alice"},
		SourceIP: netip.MustParseAddr("192.0.2.10"),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.WS.Read(ctx)
	if err != nil || string(msg) != "pinned-ok:alice" {
		t.Fatalf("unexpected reply: %q %v", msg, err)
	}
	conn.Close()

	cancel()
	<-done
	waitForOnline(t, fleet, "node-pinned", false)
}

func TestClientCAMTLS(t *testing.T) {
	serverCA := newTestCA(t, "server-ca")
	trustedCA := newTestCA(t, "trusted-client-ca")
	untrustedCA := newTestCA(t, "untrusted-client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})

	// Matching DNS SAN for explicit ClientDNSName.
	sanCert, _, _ := trustedCA.issueLeaf(t, leafOptions{
		cn:       "ignored-cn",
		dnsNames: []string{"node-san.cluster.internal"},
		eku:      []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	// Wrong DNS SAN even though CN matches ClientDNSName — must be rejected.
	wrongSANCert, _, _ := trustedCA.issueLeaf(t, leafOptions{
		cn:       "node-san.cluster.internal",
		dnsNames: []string{"other.cluster.internal"},
		eku:      []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	// Untrusted CA with matching DNS SAN — must be rejected.
	untrustedCert, _, _ := untrustedCA.issueLeaf(t, leafOptions{
		dnsNames: []string{"node-san.cluster.internal"},
		eku:      []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	// CN-only cert (no SANs) matching default Worker.ID.
	cnOnlyCert, _, _ := trustedCA.issueLeaf(t, leafOptions{
		cn:  "node-cn",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	wrongCNCert, _, _ := trustedCA.issueLeaf(t, leafOptions{
		cn:  "someone-else",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})

	fleet, err := NewPrivateFleet("", []Enrollment{
		{Worker: Worker{ID: "node-san", Label: "SAN"}, ClientCA: trustedCA.pool, ClientDNSName: "node-san.cluster.internal"},
		{Worker: Worker{ID: "node-cn", Label: "CN"}, ClientCA: trustedCA.pool},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := newMTLSServer(t, fleet, serverCert)
	controlURL := srv.URL + controlRoute

	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{wrongSANCert}}, "node-san", ""); code != http.StatusUnauthorized {
		t.Fatalf("wrong SAN with matching CN: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{untrustedCert}}, "node-san", ""); code != http.StatusUnauthorized {
		t.Fatalf("untrusted CA: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{wrongCNCert}}, "node-cn", ""); code != http.StatusUnauthorized {
		t.Fatalf("wrong CN: got %d, want 401", code)
	}

	// Both valid SAN cert and valid CN-only cert connect and register.
	for _, tc := range []struct {
		id   string
		cert tls.Certificate
	}{
		{"node-san", sanCert},
		{"node-cn", cnOnlyCert},
	} {
		t.Run(tc.id, func(t *testing.T) {
			ctl, dataWS, err := PrivateNodeEndpointsWithOptions(srv.URL, "", tc.id, "", &tls.Config{
				RootCAs:      serverCA.pool,
				Certificates: []tls.Certificate{tc.cert},
			}, "")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			done := make(chan error, 1)
			go func() {
				done <- ctl.RunData(ctx, dataWS, func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
					return func(ctx context.Context, _ *websocket.Conn) error { <-ctx.Done(); return ctx.Err() }, nil
				})
			}()
			waitForOnline(t, fleet, tc.id, true)
			cancel()
			<-done
			waitForOnline(t, fleet, tc.id, false)
		})
	}
}

func TestDualMTLSAndBearerAndBearerOnly(t *testing.T) {
	serverCA := newTestCA(t, "server-ca")
	clientCA := newTestCA(t, "client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	dualCert, _, dualSum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-dual",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	anyCert, _, anySum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-any",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	wrongCert, _, _ := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-dual",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	dualSecret, dualDigest := dataCred('D')
	anySecret, anyDigest := dataCred('A')
	wrongSecret, _ := dataCred('Z')
	bearerSecret, bearerDigest := dataCred('B')

	fleet, err := NewPrivateFleet("", []Enrollment{
		{Worker: Worker{ID: "node-dual", Label: "Dual"}, ControlDigest: dualDigest, ClientCertSHA256: dualSum, RequireAllAuth: true},
		{Worker: Worker{ID: "node-any", Label: "Any"}, ControlDigest: anyDigest, ClientCertSHA256: anySum, RequireAllAuth: false},
		{Worker: Worker{ID: "node-bearer", Label: "Bearer"}, ControlDigest: bearerDigest},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := newMTLSServer(t, fleet, serverCert)
	controlURL := srv.URL + controlRoute

	// RequireAllAuth=true node rejects missing Bearer, wrong Bearer, missing cert, wrong cert.
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{dualCert}}, "node-dual", ""); code != http.StatusUnauthorized {
		t.Fatalf("dual missing bearer: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{dualCert}}, "node-dual", "Bearer "+wrongSecret); code != http.StatusUnauthorized {
		t.Fatalf("dual wrong bearer: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool}, "node-dual", "Bearer "+dualSecret); code != http.StatusUnauthorized {
		t.Fatalf("dual missing cert: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{wrongCert}}, "node-dual", "Bearer "+dualSecret); code != http.StatusUnauthorized {
		t.Fatalf("dual wrong cert: got %d, want 401", code)
	}

	// RequireAllAuth=false ("any") node rejects missing both, invalid Bearer (even with valid cert),
	// and invalid cert (even with valid Bearer).
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool}, "node-any", ""); code != http.StatusUnauthorized {
		t.Fatalf("any missing both: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{anyCert}}, "node-any", "Bearer "+wrongSecret); code != http.StatusUnauthorized {
		t.Fatalf("any invalid bearer with valid cert: got %d, want 401", code)
	}
	if code := doTLSRequest(t, controlURL, &tls.Config{RootCAs: serverCA.pool, Certificates: []tls.Certificate{wrongCert}}, "node-any", "Bearer "+anySecret); code != http.StatusUnauthorized {
		t.Fatalf("any invalid cert with valid bearer: got %d, want 401", code)
	}

	// RequireAllAuth=false accepts Bearer-only, mTLS-only, and both.
	for _, tc := range []struct {
		name string
		cred string
		cert []tls.Certificate
	}{
		{"bearer-only", anySecret, nil},
		{"mtls-only", "", []tls.Certificate{anyCert}},
		{"both", anySecret, []tls.Certificate{anyCert}},
	} {
		t.Run("any-"+tc.name, func(t *testing.T) {
			ctl, dataWS, err := PrivateNodeEndpointsWithOptions(srv.URL, "", "node-any", tc.cred, &tls.Config{
				RootCAs:      serverCA.pool,
				Certificates: tc.cert,
			}, "")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			done := make(chan error, 1)
			go func() {
				done <- ctl.RunData(ctx, dataWS, func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
					return func(ctx context.Context, _ *websocket.Conn) error { <-ctx.Done(); return ctx.Err() }, nil
				})
			}()
			waitForOnline(t, fleet, "node-any", true)
			cancel()
			<-done
			waitForOnline(t, fleet, "node-any", false)
		})
	}

	// RequireAllAuth=true node succeeds when both cert and Bearer token are provided.
	dualCtl, dualData, err := PrivateNodeEndpointsWithOptions(srv.URL, "", "node-dual", dualSecret, &tls.Config{
		RootCAs:      serverCA.pool,
		Certificates: []tls.Certificate{dualCert},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dualDone := make(chan error, 1)
	go func() {
		dualDone <- dualCtl.RunData(ctx, dualData, func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, _ *websocket.Conn) error { <-ctx.Done(); return ctx.Err() }, nil
		})
	}()
	waitForOnline(t, fleet, "node-dual", true)

	// Bearer-only node continues to work cleanly without any client cert.
	bearerCtl, bearerData, err := PrivateNodeEndpointsWithOptions(srv.URL, "", "node-bearer", bearerSecret, &tls.Config{
		RootCAs: serverCA.pool,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	bearerDone := make(chan error, 1)
	go func() {
		bearerDone <- bearerCtl.RunData(ctx, bearerData, func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, _ *websocket.Conn) error { <-ctx.Done(); return ctx.Err() }, nil
		})
	}()
	waitForOnline(t, fleet, "node-bearer", true)

	cancel()
	<-dualDone
	<-bearerDone
	waitForOnline(t, fleet, "node-dual", false)
	waitForOnline(t, fleet, "node-bearer", false)
}

func TestWorkspaceDataIdentityAndDialAddress(t *testing.T) {
	serverCA := newTestCA(t, "coord-ca")
	clientCA := newTestCA(t, "node-ca")
	// Server cert is valid ONLY for DNS name "coordinator.example", NOT 127.0.0.1.
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:       "coordinator.example",
		dnsNames: []string{"coordinator.example"},
		eku:      []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	nodeCert, _, _ := clientCA.issueLeaf(t, leafOptions{
		dnsNames: []string{"nat-worker-1.cluster.test"},
		eku:      []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})

	fleet, err := NewPrivateFleet("/hub", []Enrollment{
		{Worker: Worker{ID: "nat-worker-1", Label: "NAT Worker"}, ClientCA: clientCA.pool, ClientDNSName: "nat-worker-1.cluster.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var nilFleet *PrivateFleet
	if nilFleet.IsOnline("nat-worker-1") {
		t.Fatal("nil fleet reported online")
	}
	if fleet.IsOnline("nat-worker-1") {
		t.Fatal("node online before connecting")
	}

	srv := newMTLSServer(t, fleet, serverCert)
	dialAddr := srv.Listener.Addr().String()

	// Dial via publicOrigin hostname while routing TCP to local listener via DialAddress.
	ctl, dataWS, err := PrivateNodeEndpointsWithOptions(
		"https://coordinator.example",
		"/hub",
		"nat-worker-1",
		"",
		&tls.Config{
			RootCAs:      serverCA.pool,
			Certificates: []tls.Certificate{nodeCert},
		},
		dialAddr,
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	gotSpec := make(chan DataSpec, 1)
	done := make(chan error, 1)
	go func() {
		done <- ctl.RunData(ctx, dataWS, func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			gotSpec <- s
			return func(ctx context.Context, ws *websocket.Conn) error {
				c := websocket.NetConn(ctx, ws, websocket.MessageBinary)
				_, err := io.Copy(c, c)
				return err
			}, nil
		})
	}()
	waitForOnline(t, fleet, "nat-worker-1", true)

	rawHandle := bytes.Repeat([]byte{0x5a}, 32)
	handle := base64.RawURLEncoding.EncodeToString(rawHandle)
	wantID := &DataIdentity{
		Handle:   handle,
		Subject:  "oidc-sub|alice@example.com",
		Username: "alice",
	}

	life, stopLife := context.WithCancel(ctx)
	defer stopLife()
	conn, err := fleet.OpenWorkspace(ctx, ExistingAccess{
		Session:  "browser-session",
		Lifetime: life,
		Binding:  TerminalBinding{Worker: "nat-worker-1", Principal: "alice"},
		SourceIP: netip.MustParseAddr("198.51.100.7"),
		Identity: wantID,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	select {
	case s := <-gotSpec:
		if s.Operation != WorkspaceOperation || s.Identity == nil || *s.Identity != *wantID {
			t.Fatalf("unexpected DataSpec identity: %#v", s.Identity)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	stream := websocket.NetConn(ctx, conn.WS, websocket.MessageBinary)
	payload := []byte("hello-over-mtls-dial-override")
	if _, err := stream.Write(payload); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len(payload))
	if _, err := io.ReadFull(stream, buf); err != nil || !bytes.Equal(buf, payload) {
		t.Fatalf("echo mismatch: %q %v", buf, err)
	}

	// Verify DataSpec rejects invalid DataIdentity and non-workspace Identity.
	invalidSpecs := []DataSpec{
		{
			Operation: WorkspaceOperation,
			Worker:    "nat-worker-1",
			Principal: "alice",
			SourceIP:  netip.MustParseAddr("198.51.100.7"),
			Identity:  &DataIdentity{Handle: "too-short", Subject: "sub", Username: "alice"},
		},
		{
			Operation: WorkspaceOperation,
			Worker:    "nat-worker-1",
			Principal: "alice",
			SourceIP:  netip.MustParseAddr("198.51.100.7"),
			Identity:  &DataIdentity{Handle: handle, Subject: "bad\nsub", Username: "alice"},
		},
		{
			Operation: WorkspaceOperation,
			Worker:    "nat-worker-1",
			Principal: "alice",
			SourceIP:  netip.MustParseAddr("198.51.100.7"),
			Identity:  &DataIdentity{Handle: handle, Subject: "sub", Username: "root"},
		},
		{
			Operation:     "",
			Worker:        "nat-worker-1",
			Principal:     "alice",
			Terminal:      "term-1",
			RunGeneration: "gen-1",
			SourceIP:      netip.MustParseAddr("198.51.100.7"),
			Identity:      wantID,
		},
	}
	for i, spec := range invalidSpecs {
		if spec.valid() {
			t.Fatalf("case %d: expected invalid DataSpec", i)
		}
	}

	conn.Close()
	cancel()
	<-done
	waitForOnline(t, fleet, "nat-worker-1", false)
}

func TestRunDataEndpointsFailover(t *testing.T) {
	serverCA := newTestCA(t, "failover-server-ca")
	clientCA := newTestCA(t, "failover-client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	nodeCert, _, nodeSum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-fo",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	primarySecret, _ := dataCred('P')

	// Create a closed local address for the down primary (Bearer) coordinator.
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()

	// Healthy secondary coordinator uses mTLS-only authentication.
	secondaryFleet, err := NewPrivateFleet("/backup", []Enrollment{
		{Worker: Worker{ID: "node-fo", Label: "Failover Node"}, ClientCertSHA256: nodeSum},
	})
	if err != nil {
		t.Fatal(err)
	}
	secondarySrv := newMTLSServer(t, secondaryFleet, serverCert)

	primaryCtl, primaryData, err := PrivateNodeEndpointsWithOptions(
		"https://"+deadAddr,
		"",
		"node-fo",
		primarySecret,
		&tls.Config{RootCAs: serverCA.pool},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	secondaryCtl, secondaryData, err := PrivateNodeEndpointsWithOptions(
		secondarySrv.URL,
		"/backup",
		"node-fo",
		"",
		&tls.Config{
			RootCAs:      serverCA.pool,
			Certificates: []tls.Certificate{nodeCert},
		},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	targets := []DataEndpointTarget{
		{Control: primaryCtl, DataURL: primaryData},
		{Control: secondaryCtl, DataURL: secondaryData},
	}

	// Upfront validation errors.
	if err := RunDataEndpoints(context.Background(), nil, "failover", func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
		return nil, ErrAttachment
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty targets: got %v, want ErrInvalid", err)
	}
	if err := RunDataEndpoints(context.Background(), targets, "unknown", func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
		return nil, ErrAttachment
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad strategy: got %v, want ErrInvalid", err)
	}
	if err := RunDataEndpoints(context.Background(), targets, "failover", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil prepare: got %v, want ErrInvalid", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- RunDataEndpoints(ctx, targets, "failover", func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, ws *websocket.Conn) error {
				return ws.Write(ctx, websocket.MessageText, []byte("failover-stream:"+s.Principal))
			}, nil
		})
	}()

	waitForOnline(t, secondaryFleet, "node-fo", true)

	life, stopLife := context.WithCancel(ctx)
	defer stopLife()
	conn, err := secondaryFleet.OpenWorkspace(ctx, ExistingAccess{
		Session:  "fo-sess",
		Lifetime: life,
		Binding:  TerminalBinding{Worker: "node-fo", Principal: "alice"},
		SourceIP: netip.MustParseAddr("192.0.2.99"),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.WS.Read(ctx)
	if err != nil || string(msg) != "failover-stream:alice" {
		t.Fatalf("unexpected failover stream payload: %q %v", msg, err)
	}
	conn.Close()

	cancel()
	<-done
	waitForOnline(t, secondaryFleet, "node-fo", false)
}

func TestRunDataEndpointsAll(t *testing.T) {
	serverCA := newTestCA(t, "all-server-ca")
	clientCA := newTestCA(t, "all-client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	nodeCert, _, nodeSum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-all",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	secret, digest := dataCred('M')

	// Coordinator 1: Bearer-only.
	fleetBearer, err := NewPrivateFleet("/c1", []Enrollment{
		{Worker: Worker{ID: "node-all", Label: "All Node"}, ControlDigest: digest},
	})
	if err != nil {
		t.Fatal(err)
	}
	srvBearer := newMTLSServer(t, fleetBearer, serverCert)

	// Coordinator 2: mTLS-only.
	fleetMTLS, err := NewPrivateFleet("/c2", []Enrollment{
		{Worker: Worker{ID: "node-all", Label: "All Node"}, ClientCertSHA256: nodeSum},
	})
	if err != nil {
		t.Fatal(err)
	}
	srvMTLS := newMTLSServer(t, fleetMTLS, serverCert)

	ctl1, data1, err := PrivateNodeEndpointsWithOptions(srvBearer.URL, "/c1", "node-all", secret, &tls.Config{
		RootCAs: serverCA.pool,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	ctl2, data2, err := PrivateNodeEndpointsWithOptions(srvMTLS.URL, "/c2", "node-all", "", &tls.Config{
		RootCAs:      serverCA.pool,
		Certificates: []tls.Certificate{nodeCert},
	}, "")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- RunDataEndpoints(ctx, []DataEndpointTarget{
			{Control: ctl1, DataURL: data1},
			{Control: ctl2, DataURL: data2},
		}, "all", func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, ws *websocket.Conn) error {
				return ws.Write(ctx, websocket.MessageText, []byte("ok:"+s.Principal))
			}, nil
		})
	}()

	waitForOnline(t, fleetBearer, "node-all", true)
	waitForOnline(t, fleetMTLS, "node-all", true)

	life, stopLife := context.WithCancel(ctx)
	defer stopLife()
	for _, tc := range []struct {
		name      string
		fleet     *PrivateFleet
		principal string
	}{
		{"bearer-coord", fleetBearer, "alice"},
		{"mtls-coord", fleetMTLS, "bob"},
	} {
		conn, err := tc.fleet.OpenWorkspace(ctx, ExistingAccess{
			Session:  "sess-" + tc.name,
			Lifetime: life,
			Binding:  TerminalBinding{Worker: "node-all", Principal: tc.principal},
			SourceIP: netip.MustParseAddr("192.0.2.55"),
		})
		if err != nil {
			t.Fatalf("%s open workspace: %v", tc.name, err)
		}
		_, msg, err := conn.WS.Read(ctx)
		if err != nil || string(msg) != "ok:"+tc.principal {
			t.Fatalf("%s unexpected payload: %q %v", tc.name, msg, err)
		}
		conn.Close()
	}

	cancel()
	<-done
	waitForOnline(t, fleetBearer, "node-all", false)
	waitForOnline(t, fleetMTLS, "node-all", false)
}

func TestRunDataEndpointsPreemptiveFailback(t *testing.T) {
	origInterval := failbackProbeInterval
	origDrain := failbackDrainDelay
	failbackProbeInterval = 50 * time.Millisecond
	failbackDrainDelay = 80 * time.Millisecond
	t.Cleanup(func() {
		failbackProbeInterval = origInterval
		failbackDrainDelay = origDrain
	})

	serverCA := newTestCA(t, "fb-server-ca")
	clientCA := newTestCA(t, "fb-client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	nodeCert, _, nodeSum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-fb",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	secondarySecret, secondaryDigest := dataCred('S')

	// Reserve a loopback port for Primary (index 0, mTLS), keeping it down initially.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	primaryAddr := ln.Addr().String()
	_ = ln.Close()

	primaryFleet, err := NewPrivateFleet("/primary", []Enrollment{
		{Worker: Worker{ID: "node-fb", Label: "Failback Node"}, ClientCertSHA256: nodeSum},
	})
	if err != nil {
		t.Fatal(err)
	}
	secondaryFleet, err := NewPrivateFleet("/secondary", []Enrollment{
		{Worker: Worker{ID: "node-fb", Label: "Failback Node"}, ControlDigest: secondaryDigest},
	})
	if err != nil {
		t.Fatal(err)
	}
	secondarySrv := newMTLSServer(t, secondaryFleet, serverCert)

	primaryCtl, primaryData, err := PrivateNodeEndpointsWithOptions(
		"https://"+primaryAddr,
		"/primary",
		"node-fb",
		"",
		&tls.Config{
			RootCAs:      serverCA.pool,
			Certificates: []tls.Certificate{nodeCert},
		},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	secondaryCtl, secondaryData, err := PrivateNodeEndpointsWithOptions(
		secondarySrv.URL,
		"/secondary",
		"node-fb",
		secondarySecret,
		&tls.Config{RootCAs: serverCA.pool},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- RunDataEndpoints(ctx, []DataEndpointTarget{
			{Control: primaryCtl, DataURL: primaryData},
			{Control: secondaryCtl, DataURL: secondaryData},
		}, "failover", func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, ws *websocket.Conn) error {
				if err := ws.Write(ctx, websocket.MessageText, []byte("served:"+s.Principal)); err != nil {
					return err
				}
				if s.Principal == "via-secondary" {
					<-ctx.Done()
					return ctx.Err()
				}
				return nil
			}, nil
		})
	}()
	defer func() {
		cancel()
		<-done
	}()

	// Primary is down -> node connects to Secondary (Bearer) and serves traffic.
	waitForOnline(t, secondaryFleet, "node-fb", true)
	if primaryFleet.IsOnline("node-fb") {
		t.Fatal("primary should not be online yet")
	}

	life1, stopLife1 := context.WithCancel(ctx)
	defer stopLife1()
	secConn, err := secondaryFleet.OpenWorkspace(ctx, ExistingAccess{
		Session:  "fb-sec",
		Lifetime: life1,
		Binding:  TerminalBinding{Worker: "node-fb", Principal: "via-secondary"},
		SourceIP: netip.MustParseAddr("192.0.2.70"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer secConn.Close()
	_, msg, err := secConn.WS.Read(ctx)
	if err != nil || string(msg) != "served:via-secondary" {
		t.Fatalf("unexpected secondary reply: %q %v", msg, err)
	}

	// Bring Primary (index 0, mTLS) back up on primaryAddr.
	primaryLn, err := net.Listen("tcp", primaryAddr)
	if err != nil {
		t.Fatalf("rebind primary listener %s: %v", primaryAddr, err)
	}
	primarySrv := httptest.NewUnstartedServer(primaryFleet)
	_ = primarySrv.Listener.Close()
	primarySrv.Listener = primaryLn
	primarySrv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequestClientCert,
	}
	primarySrv.StartTLS()
	defer primarySrv.Close()

	// Node automatically detects Primary recovery, disconnects Secondary, and fails back to Primary.
	waitForOnline(t, primaryFleet, "node-fb", true)
	waitForOnline(t, secondaryFleet, "node-fb", false)

	// Lingering failover data stream closes gracefully after failbackDrainDelay.
	drainCtx, stopDrain := context.WithTimeout(ctx, 2*time.Second)
	defer stopDrain()
	if _, _, err := secConn.WS.Read(drainCtx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected lingering failover stream to close after failback drain, got %v", err)
	}

	life2, stopLife2 := context.WithCancel(ctx)
	defer stopLife2()
	priConn, err := primaryFleet.OpenWorkspace(ctx, ExistingAccess{
		Session:  "fb-pri",
		Lifetime: life2,
		Binding:  TerminalBinding{Worker: "node-fb", Principal: "via-primary"},
		SourceIP: netip.MustParseAddr("192.0.2.71"),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, msg, err = priConn.WS.Read(ctx)
	if err != nil || string(msg) != "served:via-primary" {
		t.Fatalf("unexpected primary reply: %q %v", msg, err)
	}
	priConn.Close()
}

func TestRunDataEndpointsFailbackAntiFlapping(t *testing.T) {
	origInterval := failbackProbeInterval
	failbackProbeInterval = 50 * time.Millisecond
	t.Cleanup(func() { failbackProbeInterval = origInterval })

	serverCA := newTestCA(t, "flap-server-ca")
	clientCA := newTestCA(t, "flap-client-ca")
	serverCert, _, _ := serverCA.issueLeaf(t, leafOptions{
		cn:  "127.0.0.1",
		ips: []net.IP{net.ParseIP("127.0.0.1")},
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	nodeCert, _, nodeSum := clientCA.issueLeaf(t, leafOptions{
		cn:  "node-flap",
		eku: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	secondarySecret, secondaryDigest := dataCred('F')

	primaryFleet, err := NewPrivateFleet("/primary", []Enrollment{
		{Worker: Worker{ID: "node-flap", Label: "Flap Node"}, ClientCertSHA256: nodeSum},
	})
	if err != nil {
		t.Fatal(err)
	}
	secondaryFleet, err := NewPrivateFleet("/secondary", []Enrollment{
		{Worker: Worker{ID: "node-flap", Label: "Flap Node"}, ControlDigest: secondaryDigest},
	})
	if err != nil {
		t.Fatal(err)
	}

	var primaryHealthy atomic.Bool
	var primaryAttempts atomic.Int32
	primaryHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !primaryHealthy.Load() {
			primaryAttempts.Add(1)
			http.Error(w, "backend unavailable", http.StatusServiceUnavailable)
			return
		}
		primaryFleet.ServeHTTP(w, r)
	})

	primarySrv := newMTLSServer(t, primaryHandler, serverCert)
	secondarySrv := newMTLSServer(t, secondaryFleet, serverCert)

	primaryCtl, primaryData, err := PrivateNodeEndpointsWithOptions(
		primarySrv.URL,
		"/primary",
		"node-flap",
		"",
		&tls.Config{
			RootCAs:      serverCA.pool,
			Certificates: []tls.Certificate{nodeCert},
		},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	secondaryCtl, secondaryData, err := PrivateNodeEndpointsWithOptions(
		secondarySrv.URL,
		"/secondary",
		"node-flap",
		secondarySecret,
		&tls.Config{RootCAs: serverCA.pool},
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- RunDataEndpoints(ctx, []DataEndpointTarget{
			{Control: primaryCtl, DataURL: primaryData},
			{Control: secondaryCtl, DataURL: secondaryData},
		}, "failover", func(_ context.Context, _ DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, _ *websocket.Conn) error { <-ctx.Done(); return ctx.Err() }, nil
		})
	}()
	defer func() {
		cancel()
		<-done
	}()

	// Initial attempt on Primary gets 503 -> node falls back to Secondary.
	waitForOnline(t, secondaryFleet, "node-flap", true)

	// Wait for the first preemptive failback attempt (attempt #2) to hit 503 and trigger cooldown.
	waitDeadline := time.After(3 * time.Second)
	for primaryAttempts.Load() < 2 {
		select {
		case <-waitDeadline:
			t.Fatalf("expected failback probe attempt, got %d", primaryAttempts.Load())
		case <-time.After(10 * time.Millisecond):
		}
	}

	// Node must return to Secondary and honor exponential cooldown rather than hot-looping.
	waitForOnline(t, secondaryFleet, "node-flap", true)
	time.Sleep(220 * time.Millisecond)
	attempts := primaryAttempts.Load()
	if attempts > 4 {
		t.Fatalf("expected anti-flapping cooldown to bound 503 failback attempts, got %d", attempts)
	}
	waitForOnline(t, secondaryFleet, "node-flap", true)

	// Once Primary stops returning 503, node fails back after cooldown expires.
	primaryHealthy.Store(true)
	waitForOnline(t, primaryFleet, "node-flap", true)
	waitForOnline(t, secondaryFleet, "node-flap", false)
}
