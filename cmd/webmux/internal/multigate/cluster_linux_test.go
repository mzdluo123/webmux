package multigate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClusterCatalogAndRevocation(t *testing.T) {
	var revoked atomic.Bool
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if revoked.Load() {
			w.Write([]byte(`{"sub":"subject","preferred_username":"alice","nodes":["2"]}`))
			return
		}
		w.Write([]byte(`{"sub":"subject","preferred_username":"alice","nodes":["1"]}`))
	}))
	defer idp.Close()
	p := (&oidc.ProviderConfig{IssuerURL: idp.URL, UserInfoURL: idp.URL}).NewProvider(context.Background())
	login := &OIDCClient{provider: p, httpClient: idp.Client(), base: "/tools"}
	s := &clusterLogin{token: &oauth2.Token{AccessToken: "test"}, actor: verifiedActor{subject: "subject", username: "alice"}, expires: time.Now().Add(time.Hour)}
	site := &clusterSite{clusterState: &clusterState{cfg: ClusterConfig{ResourceClaim: "nodes"}, nodes: map[string]*clusterNode{"one": {resource: "1"}, "two": {resource: "2"}}}, host: "example.org", sessions: map[string]*clusterLogin{"test": s}, login: login}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "https://example.org/tools/"+path, nil)
		r.AddCookie(login.base.Cookie(clusterCookie, "test", 300))
		site.ServeHTTP(w, r)
		return w
	}
	w := get("api/servers")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"slug":"one"`) || strings.Contains(w.Body.String(), "two") {
		t.Fatal(w.Body.String())
	}
	if get("two/").Code != 403 {
		t.Fatal("direct navigation must use the same permissions")
	}
	revoked.Store(true)
	s.refreshed = time.Time{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go site.watch(ctx, cancel, s, "1", time.Millisecond)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stream still active")
	}
	if get("one/").Code != 403 || !strings.Contains(get("api/servers").Body.String(), `"slug":"two"`) {
		t.Fatal("stale grants")
	}
}
func TestClusterNodeRequiresVerifiedPeer(t *testing.T) {
	r := httptest.NewRequest("GET", "https://example.org/", nil)
	r.Header.Set(identityHeader, "invalid")
	if (&Gateway{}).clusterSession(r, netip.MustParseAddr("192.0.2.1")) != nil {
		t.Fatal("unverified request")
	}
}

type clusterTestResolver struct{ user User }

func (a clusterTestResolver) ResolveVerified(_ context.Context, issuer, subject, name string) (User, error) {
	if issuer != "https://id.example" || subject != "person" || name != a.user.Name {
		return User{}, context.Canceled
	}
	return a.user, nil
}
func TestClusterWorker(t *testing.T) {
	fixture, f := gatewayFixture(t, false)
	opts := fixture.opt
	opts.OIDC = nil
	opts.ClusterResolver = clusterTestResolver{f.users["alice"]}
	opts.ClusterIssuer = "https://id.example"
	opts.BasePath = "/tools/one"
	gateway, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(gateway)
	pool := x509.NewCertPool()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, leaf, leaf, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	client, err := x509.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	pool.AddCert(client)
	server.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	server.StartTLS()
	defer server.Close()
	pool.AddCert(server.Certificate())
	proxy := newClusterProxy(server.Listener.Addr().String(), &tls.Config{RootCAs: pool, Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: priv}}})
	login := &OIDCClient{base: "/tools"}
	s := &clusterLogin{actor: verifiedActor{username: "alice", subject: "person"}, allowed: map[string]bool{"1": true}, refreshed: time.Now(), expires: time.Now().Add(time.Hour), handles: map[string]string{}}
	origin, _ := url.Parse(fixtureOrigin)
	site := &clusterSite{clusterState: &clusterState{nodes: map[string]*clusterNode{"one": {resource: "1", proxy: proxy}}}, host: origin.Host, sessions: map[string]*clusterLogin{"test": s}, login: login}
	for range 2 {
		r := httptest.NewRequest("GET", fixtureOrigin+"/tools/one/", nil)
		r.AddCookie(login.base.Cookie(clusterCookie, "test", 300))
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != "alice" || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%d %q", w.Code, w.Body.String())
		}
	}
	if f.logins != 1 {
		t.Fatal("expected one login")
	}
}
