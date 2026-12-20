//go:build linux

package multigate

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

type mountedOIDCResolver struct{}

func (mountedOIDCResolver) ResolveVerified(context.Context, string, string, string) (User, error) {
	return User{}, nil
}

func TestNestedOIDCRegistrationAndBrowserCookie(t *testing.T) {
	// Production uses the normal system trust store. Give this isolated
	// discovery fixture an explicit root; do not disable TLS validation.

	fake := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		issuer := "https://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	}))
	defer fake.Close()

	old := http.DefaultTransport
	transport := old.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	transport.TLSClientConfig.RootCAs.AddCert(fake.Certificate())
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = old; transport.CloseIdleConnections() })
	client, err := NewOIDC(t.Context(), OIDCOptions{Issuer: fake.URL, ClientID: "fixture", ClientSecret: "unused", PublicOrigin: "https://webmux.example", BasePath: "/lab/terminal/", UsernameClaim: "preferred_username", Resolver: mountedOIDCResolver{}})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	client.Begin(r, httptest.NewRequest("GET", "https://webmux.example/lab/terminal/__webmux/oidc", nil))
	loc, err := url.Parse(r.Header().Get("Location"))
	if err != nil || loc.Query().Get("redirect_uri") != "https://webmux.example/lab/terminal/__webmux/callback" || r.Code != 303 {
		t.Fatalf("bad OIDC registration URL; status=%d err=%v", r.Code, err)
	}
	c := r.Result().Cookies()
	if len(c) != 1 || c[0].Path != "/lab/terminal/" || c[0].Name == oidcCookie || !c[0].HttpOnly || !c[0].Secure {
		t.Fatal("unscoped OIDC transaction cookie")
	}
}
