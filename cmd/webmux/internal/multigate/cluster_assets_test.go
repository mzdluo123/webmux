//go:build linux || windows

package multigate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClusterEmbeddedCatalogAssetsAndOverride(t *testing.T) {
	login := &OIDCClient{base: "/webmux", opts: OIDCOptions{PublicOrigin: "https://portal.example.test"}}
	alice := &clusterLogin{actor: verifiedActor{subject: "sub-alice", username: "alice"}, expires: time.Now().Add(time.Hour)}
	site := &clusterSite{
		clusterState: &clusterState{
			cfg: ClusterConfig{
				Frontend: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/icon.svg" {
						w.Header().Set("Content-Type", "image/svg+xml")
						_, _ = w.Write([]byte(`<svg id="frontend-icon"></svg>`))
						return
					}
					http.NotFound(w, r)
				}),
			},
			nodes: map[string]*clusterNode{
				"win-1": {platform: "windows", mode: clusterModeSingleUser, grant: "workspace"},
			},
			rules: map[string]map[string]ClusterRule{
				"sub-alice": {"win-1": {Subject: "sub-alice", Node: "win-1", Admin: true}},
			},
			labels: map[string]clusterLabel{},
		},
		host:     "portal.example.test",
		sessions: map[string]*clusterLogin{"alice": alice},
		login:    login,
	}

	reqAsset := func(method, rel, cookieVal string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://portal.example.test/webmux/"+rel, nil)
		if cookieVal != "" {
			r.AddCookie(login.base.Cookie(clusterCookie, cookieVal, 300))
		}
		w := httptest.NewRecorder()
		site.ServeHTTP(w, r)
		return w
	}

	// Unauthenticated subresource requests return 401 JSON without touching OIDC flow cookies.
	for _, sub := range []string{"master.css", "servers.js", "icon.svg"} {
		w := reqAsset(http.MethodGet, sub, "")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s status = %d, want 401", sub, w.Code)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Fatalf("unauthenticated %s unexpectedly set cookies: %+v", sub, w.Result().Cookies())
		}
	}

	// Authenticated catalog root and embedded assets work with Assets="".
	for _, tc := range []struct {
		rel      string
		wantType string
		wantBody string
	}{
		{rel: "", wantType: "text/html", wantBody: "选择服务器"},
		{rel: "index.html", wantType: "text/html", wantBody: "./servers.js"},
		{rel: "master.css", wantType: "text/css", wantBody: "body"},
		{rel: "servers.js", wantType: "text/javascript", wantBody: "./api/servers"},
		{rel: "icon.svg", wantType: "image/svg+xml", wantBody: "frontend-icon"},
	} {
		w := reqAsset(http.MethodGet, tc.rel, "alice")
		if w.Code != http.StatusOK {
			t.Fatalf("GET %q status = %d, want 200", tc.rel, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, tc.wantType) {
			t.Fatalf("GET %q Content-Type = %q, want prefix %q", tc.rel, ct, tc.wantType)
		}
		if !strings.Contains(w.Body.String(), tc.wantBody) {
			t.Fatalf("GET %q body missing %q", tc.rel, tc.wantBody)
		}
		if gotCSP := w.Header().Get("Content-Security-Policy"); gotCSP != clusterCatalogCSP {
			t.Fatalf("GET %q CSP = %q, want %q", tc.rel, gotCSP, clusterCatalogCSP)
		}
	}

	// Fallback SVG icon works when Frontend is unavailable (503/404) or nil.
	site.cfg.Frontend = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "frontend build unavailable", http.StatusServiceUnavailable)
	})
	if w := reqAsset(http.MethodGet, "icon.svg", "alice"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<svg") {
		t.Fatalf("fallback icon.svg on 503 Frontend failed: %d %s", w.Code, w.Body.String())
	}
	site.cfg.Frontend = nil
	if w := reqAsset(http.MethodGet, "icon.svg", "alice"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<svg") {
		t.Fatalf("fallback icon.svg failed: %d %s", w.Code, w.Body.String())
	}

	// Disk Assets directory overrides specific present files while missing ones fall back to embedded.
	customDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(customDir, "index.html"), []byte("<!doctype html><title>Custom Fleet</title>"), 0o600); err != nil {
		t.Fatal(err)
	}
	site.cfg.Assets = customDir
	if w := reqAsset(http.MethodGet, "", "alice"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Custom Fleet") {
		t.Fatalf("disk override index.html failed: %d %s", w.Code, w.Body.String())
	}
	if w := reqAsset(http.MethodGet, "servers.js", "alice"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "./api/servers") {
		t.Fatalf("fallback servers.js with custom Assets failed: %d", w.Code)
	}
}

func TestValidateAndDecodeClusterConfig(t *testing.T) {
	validJSON := `{
		"Listen": "",
		"ListenTLS": false,
		"TunnelListen": "127.0.0.1:18463",
		"Issuer": "https://idp.example.test",
		"ClientID": "wm",
		"SecretFile": "/tmp/secret",
		"Certificate": "/tmp/cert.pem",
		"Key": "/tmp/key.pem",
		"Sites": [{"Origin": "https://portal.example.test", "BasePath": "/webmux"}],
		"Nodes": {"n1": {"Platform": "windows", "Mode": "single-user", "CredentialSHA256": "` + strings.Repeat("a", 64) + `"}},
		"Rules": [{"Subject": "sub-1", "Node": "n1", "Admin": true}]
	}`
	cfg, err := DecodeClusterConfig(strings.NewReader(validJSON))
	if err != nil {
		t.Fatalf("DecodeClusterConfig valid failed: %v", err)
	}
	if cfg.Listen != "127.0.0.1:18277" {
		t.Fatalf("default Listen = %q, want 127.0.0.1:18277", cfg.Listen)
	}

	invalid := []string{
		// Neither TunnelListen nor ListenTLS.
		`{"Listen":"127.0.0.1:18277","ListenTLS":false}`,
		// Non-loopback Listen when ListenTLS is false.
		`{"Listen":"0.0.0.0:18277","ListenTLS":false,"TunnelListen":"0.0.0.0:18463"}`,
		// Unknown field rejected.
		`{"Listen":"127.0.0.1:18277","TunnelListen":"127.0.0.1:18463","Unknown":1}`,
		// Trailing garbage rejected.
		`{"Listen":"127.0.0.1:18277","TunnelListen":"127.0.0.1:18463"} {}`,
	}
	for _, raw := range invalid {
		if _, err := DecodeClusterConfig(strings.NewReader(raw)); err == nil {
			t.Errorf("expected error for invalid cluster config: %s", raw)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ServeCluster(ctx, ClusterConfig{}); err == nil {
		t.Fatal("expected ServeCluster validation error on empty config")
	}
}
