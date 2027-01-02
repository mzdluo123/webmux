//go:build linux || windows

package multigate

import (
	"bytes"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOpenClusterVaultCreateReloadAndPermissions(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "vault", "master.key")

	first, err := openClusterVault(keyPath)
	if err != nil {
		t.Fatalf("openClusterVault create: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("key file mode = %o, want 0600", got)
		}
	}
	if _, err := os.Stat(keyPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp key file should not remain, stat err = %v", err)
	}
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	if len(raw) != winVaultKeySize {
		t.Fatalf("key file size = %d, want %d", len(raw), winVaultKeySize)
	}

	reloaded, err := openClusterVault(keyPath)
	if err != nil {
		t.Fatalf("openClusterVault reload: %v", err)
	}
	if first.key != reloaded.key {
		t.Fatalf("reloaded key differs from created key")
	}

	k1, err := first.DeriveKey("https://idp.example.com", "win-box", "sub-1")
	if err != nil {
		t.Fatalf("first.DeriveKey: %v", err)
	}
	k2, err := reloaded.DeriveKey("https://idp.example.com", "win-box", "sub-1")
	if err != nil {
		t.Fatalf("reloaded.DeriveKey: %v", err)
	}
	if k1 != k2 {
		t.Fatalf("derived keys differ across reloads")
	}
}

func TestOpenClusterVaultHexAndErrors(t *testing.T) {
	dir := t.TempDir()
	want := bytes.Repeat([]byte{0xab}, winVaultKeySize)
	hexPath := filepath.Join(dir, "hex.key")
	if err := os.WriteFile(hexPath, []byte("  "+hex.EncodeToString(want)+"\n"), 0o600); err != nil {
		t.Fatalf("write hex key: %v", err)
	}
	v, err := openClusterVault(hexPath)
	if err != nil {
		t.Fatalf("openClusterVault hex: %v", err)
	}
	if !bytes.Equal(v.key[:], want) {
		t.Fatalf("hex key mismatch")
	}

	badPath := filepath.Join(dir, "bad.key")
	if err := os.WriteFile(badPath, []byte("too-short"), 0o600); err != nil {
		t.Fatalf("write bad key: %v", err)
	}
	if _, err := openClusterVault(badPath); err == nil {
		t.Fatalf("expected error for invalid vault key file")
	}
}

func TestOpenClusterVaultEphemeral(t *testing.T) {
	v1, err := openClusterVault("")
	if err != nil {
		t.Fatalf("openClusterVault ephemeral 1: %v", err)
	}
	v2, err := openClusterVault("")
	if err != nil {
		t.Fatalf("openClusterVault ephemeral 2: %v", err)
	}
	var zero [winVaultKeySize]byte
	if v1.key == zero || v2.key == zero {
		t.Fatalf("ephemeral vault key must not be zero")
	}
	if v1.key == v2.key {
		t.Fatalf("two ephemeral vaults unexpectedly generated identical keys")
	}
}

func TestClusterVaultDeriveKey(t *testing.T) {
	v, err := openClusterVault("")
	if err != nil {
		t.Fatalf("openClusterVault: %v", err)
	}

	issuer := "https://idp.example.com"
	slug := "win-workstation"
	subject := "oidc-user-42"

	k1, err := v.DeriveKey(issuer, slug, subject)
	if err != nil {
		t.Fatalf("DeriveKey 1: %v", err)
	}
	k2, err := v.DeriveKey(issuer, slug, subject)
	if err != nil {
		t.Fatalf("DeriveKey 2: %v", err)
	}
	if k1 != k2 {
		t.Fatalf("DeriveKey must be deterministic")
	}

	expected, err := hkdf.Key(sha256.New, v.key[:], []byte(issuer+"\x00"+slug), "webmux-win-cred-v1:"+subject, 32)
	if err != nil {
		t.Fatalf("hkdf.Key reference: %v", err)
	}
	if !bytes.Equal(k1[:], expected) {
		t.Fatalf("DeriveKey output does not match expected HKDF-SHA256 derivation")
	}

	diffSubject, err := v.DeriveKey(issuer, slug, "oidc-user-99")
	if err != nil {
		t.Fatalf("DeriveKey diffSubject: %v", err)
	}
	diffSlug, err := v.DeriveKey(issuer, "win-other", subject)
	if err != nil {
		t.Fatalf("DeriveKey diffSlug: %v", err)
	}
	diffIssuer, err := v.DeriveKey("https://other-idp.example.com", slug, subject)
	if err != nil {
		t.Fatalf("DeriveKey diffIssuer: %v", err)
	}
	if k1 == diffSubject || k1 == diffSlug || k1 == diffIssuer {
		t.Fatalf("derived keys must be isolated across subject, slug, and issuer")
	}

	tests := []struct {
		name    string
		issuer  string
		slug    string
		subject string
	}{
		{name: "empty issuer", issuer: "", slug: slug, subject: subject},
		{name: "empty slug", issuer: issuer, slug: "", subject: subject},
		{name: "empty subject", issuer: issuer, slug: slug, subject: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := v.DeriveKey(tt.issuer, tt.slug, tt.subject); err == nil {
				t.Fatalf("expected error for %s", tt.name)
			}
		})
	}

	var nilVault *clusterVault
	if _, err := nilVault.DeriveKey(issuer, slug, subject); err == nil {
		t.Fatalf("expected error for nil vault")
	}
}

func TestClusterVaultServeCredKey(t *testing.T) {
	v, err := openClusterVault("")
	if err != nil {
		t.Fatalf("openClusterVault: %v", err)
	}
	issuer := "https://idp.example.com"
	slug := "win-01"
	subject := "user-abc"

	req := httptest.NewRequest(http.MethodGet, winCredKeyRoute, nil)
	rec := httptest.NewRecorder()
	v.ServeCredKey(rec, req, issuer, slug, subject)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want %q", got, "private, no-store")
	}
	if got := rec.Header().Get("Pragma"); got != "no-cache" {
		t.Fatalf("Pragma = %q, want %q", got, "no-cache")
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want %q", got, "no-referrer")
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}

	var resp winCredKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response JSON: %v", err)
	}
	if resp.Version != 1 || resp.Subject != subject || resp.Slug != slug {
		t.Fatalf("unexpected response metadata: %+v", resp)
	}
	decodedKey, err := base64.StdEncoding.DecodeString(resp.Key)
	if err != nil {
		t.Fatalf("decode base64 key: %v", err)
	}
	wantKey, err := v.DeriveKey(issuer, slug, subject)
	if err != nil {
		t.Fatalf("DeriveKey: %v", err)
	}
	if !bytes.Equal(decodedKey, wantKey[:]) {
		t.Fatalf("served key differs from DeriveKey")
	}

	postReq := httptest.NewRequest(http.MethodPost, winCredKeyRoute, nil)
	postRec := httptest.NewRecorder()
	v.ServeCredKey(postRec, postReq, issuer, slug, subject)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", postRec.Code)
	}
	if got := postRec.Header().Get("Allow"); got != http.MethodGet {
		t.Fatalf("Allow = %q, want GET", got)
	}
	if got := postRec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("POST Cache-Control = %q, want private, no-store", got)
	}
}

func TestServeWindowsUnlockPage(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	serveWindowsUnlockPage(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want private, no-store", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != windowsUnlockCSP {
		t.Fatalf("CSP = %q, want %q", got, windowsUnlockCSP)
	}

	body := rec.Body.String()
	for _, needle := range []string{
		"Windows 凭据验证",
		"webmux.wincred.v1.",
		"./__webmux/win-cred-key",
		"./__webmux/win-auth/status",
		"./__webmux/win-auth/login",
		"AES-GCM",
		"reset_win_cred",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("unlock page missing expected token %q", needle)
		}
	}

	postReq := httptest.NewRequest(http.MethodPost, "/", nil)
	postRec := httptest.NewRecorder()
	serveWindowsUnlockPage(postRec, postReq)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST unlock page status = %d, want 405", postRec.Code)
	}
}

func TestServeClusterWindowsGateAndAuthRoutes(t *testing.T) {
	v, err := openClusterVault("")
	if err != nil {
		t.Fatalf("openClusterVault: %v", err)
	}

	tests := []struct {
		give string
		want bool
	}{
		{give: "/__webmux/win-auth/status", want: true},
		{give: "/__webmux/win-auth/login", want: true},
		{give: "/__webmux/win-auth/logout", want: true},
		{give: "/__webmux/win-cred-key", want: false},
		{give: "/api/sessions", want: false},
	}
	for _, tt := range tests {
		if got := isWindowsAuthRoute(tt.give); got != tt.want {
			t.Errorf("isWindowsAuthRoute(%q) = %v, want %v", tt.give, got, tt.want)
		}
	}

	// Non-Windows multi-user node must pass through untouched.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, winCredKeyRoute, nil)
	if serveClusterWindowsGate(rec, req, winCredKeyRoute, false, false, v, "https://idp.example.com", "linux-1", "u1", nil) {
		t.Fatalf("expected non-windows node to bypass windows gate")
	}

	// Cred key endpoint handled directly by coordinator vault.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, winCredKeyRoute, nil)
	if !serveClusterWindowsGate(rec, req, winCredKeyRoute, true, false, v, "https://idp.example.com", "win-1", "u1", nil) {
		t.Fatalf("expected cred key route to be handled")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("cred key status = %d, want 200", rec.Code)
	}

	// Auth route forwarded to proxyToNode.
	proxied := false
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, winAuthLoginRoute, nil)
	if !serveClusterWindowsGate(rec, req, winAuthLoginRoute, true, false, v, "https://idp.example.com", "win-1", "u1", func() {
		proxied = true
		rec.WriteHeader(http.StatusOK)
	}) {
		t.Fatalf("expected win-auth route to be handled")
	}
	if !proxied {
		t.Fatalf("expected proxyToNode to be invoked")
	}

	// Locked root serves unlock HTML.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	if !serveClusterWindowsGate(rec, req, "/", true, false, v, "https://idp.example.com", "win-1", "u1", nil) {
		t.Fatalf("expected locked root to serve unlock page")
	}
	if !strings.Contains(rec.Body.String(), "Windows 凭据验证") {
		t.Fatalf("expected unlock HTML body")
	}

	// Unlocked root passes through to SPA.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	if serveClusterWindowsGate(rec, req, "/", true, true, v, "https://idp.example.com", "win-1", "u1", nil) {
		t.Fatalf("expected unlocked root to pass through to SPA")
	}

	// Unlocked root with ?reset_win_cred=1 serves unlock page so saved creds can be cleared.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/?reset_win_cred=1", nil)
	if !serveClusterWindowsGate(rec, req, "/", true, true, v, "https://idp.example.com", "win-1", "u1", nil) {
		t.Fatalf("expected reset_win_cred=1 to serve unlock page")
	}
}

func TestWinUnlockStatusWriter(t *testing.T) {
	tests := []struct {
		name        string
		subPath     string
		method      string
		status      int
		header      http.Header
		body        string
		wantUnlock  bool
		wantChanged bool
	}{
		{
			name:        "login 200 unlocks",
			subPath:     winAuthLoginRoute,
			method:      http.MethodPost,
			status:      http.StatusOK,
			wantUnlock:  true,
			wantChanged: true,
		},
		{
			name:        "login 401 does not change",
			subPath:     winAuthLoginRoute,
			method:      http.MethodPost,
			status:      http.StatusUnauthorized,
			wantUnlock:  false,
			wantChanged: false,
		},
		{
			name:        "428 on workspace locks",
			subPath:     "/api/sessions",
			method:      http.MethodGet,
			status:      http.StatusPreconditionRequired,
			wantUnlock:  false,
			wantChanged: true,
		},
		{
			name:        "logout 204 locks",
			subPath:     winAuthLogoutRoute,
			method:      http.MethodPost,
			status:      http.StatusNoContent,
			wantUnlock:  false,
			wantChanged: true,
		},
		{
			name:        "status json unlocked true",
			subPath:     winAuthStatusRoute,
			method:      http.MethodGet,
			status:      http.StatusOK,
			body:        `{"unlocked":true,"sub":"u1"}`,
			wantUnlock:  true,
			wantChanged: true,
		},
		{
			name:        "status json unlocked false",
			subPath:     winAuthStatusRoute,
			method:      http.MethodGet,
			status:      http.StatusOK,
			body:        `{"unlocked":false,"sub":"u1"}`,
			wantUnlock:  false,
			wantChanged: true,
		},
		{
			name:        "status header unlocked",
			subPath:     winAuthStatusRoute,
			method:      http.MethodGet,
			status:      http.StatusOK,
			header:      http.Header{"X-WebMux-Win-Unlocked": []string{"1"}},
			wantUnlock:  true,
			wantChanged: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			sw := newWinUnlockStatusWriter(rec, tt.subPath)
			for k, vals := range tt.header {
				for _, val := range vals {
					sw.Header().Add(k, val)
				}
			}
			sw.WriteHeader(tt.status)
			if tt.body != "" {
				if _, err := sw.Write([]byte(tt.body)); err != nil {
					t.Fatalf("Write: %v", err)
				}
			}
			if sw.Status() != tt.status {
				t.Fatalf("Status() = %d, want %d", sw.Status(), tt.status)
			}
			if sw.Unwrap() != rec {
				t.Fatalf("Unwrap() did not return underlying ResponseWriter")
			}
			gotUnlock, gotChanged := sw.UnlockedTransition(tt.subPath, tt.method)
			if gotUnlock != tt.wantUnlock || gotChanged != tt.wantChanged {
				t.Fatalf("UnlockedTransition = (%v, %v), want (%v, %v)", gotUnlock, gotChanged, tt.wantUnlock, tt.wantChanged)
			}
		})
	}

	// Implicit 200 when Write is called without WriteHeader.
	rec := httptest.NewRecorder()
	sw := newWinUnlockStatusWriter(rec, winAuthLoginRoute)
	if _, err := sw.Write([]byte(`{"unlocked":true}`)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if sw.Status() != http.StatusOK {
		t.Fatalf("implicit Status() = %d, want 200", sw.Status())
	}
}
