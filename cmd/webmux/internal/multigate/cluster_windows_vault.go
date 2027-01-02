//go:build linux || windows

package multigate

import (
	"bytes"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	winCredKeyRoute       = "/__webmux/win-cred-key"
	winAuthStatusRoute    = "/__webmux/win-auth/status"
	winAuthLoginRoute     = "/__webmux/win-auth/login"
	winAuthLogoutRoute    = "/__webmux/win-auth/logout"
	winVaultKeySize       = 32
	winVaultKeyInfoPrefix = "webmux-win-cred-v1:"
	windowsUnlockCSP      = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'self'"
	maxWinAuthStatusBytes = 4096
)

//go:embed windows_unlock.html
var windowsUnlockHTML []byte

// clusterVault holds the coordinator's 32-byte master secret used to derive
// per-OIDC-user, per-node AES-256 keys for browser-side Windows credential storage.
type clusterVault struct {
	key [winVaultKeySize]byte
}

// openClusterVault opens or creates a persistent 32-byte master key at path.
// When path is empty, an ephemeral in-memory random key is generated.
func openClusterVault(path string) (*clusterVault, error) {
	if path == "" {
		var key [winVaultKeySize]byte
		if _, err := rand.Read(key[:]); err != nil {
			return nil, fmt.Errorf("generate ephemeral cluster vault key: %w", err)
		}
		return &clusterVault{key: key}, nil
	}
	key, err := loadOrCreateVaultKey(path)
	if err != nil {
		return nil, err
	}
	return &clusterVault{key: key}, nil
}

func loadOrCreateVaultKey(path string) ([winVaultKeySize]byte, error) {
	var zero [winVaultKeySize]byte
	raw, err := os.ReadFile(path)
	if err == nil {
		parsed, parseErr := parseVaultKey(path, raw)
		if parseErr != nil {
			return zero, parseErr
		}
		_ = protectClusterSecretFile(path)
		return parsed, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return zero, fmt.Errorf("read cluster vault key: %w", err)
	}

	var key [winVaultKeySize]byte
	if _, err := rand.Read(key[:]); err != nil {
		return zero, fmt.Errorf("generate cluster vault key: %w", err)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return zero, fmt.Errorf("create cluster vault directory: %w", err)
		}
		if err := protectClusterSecretDir(dir); err != nil {
			return zero, fmt.Errorf("protect cluster vault directory: %w", err)
		}
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, key[:], 0o600); err != nil {
		return zero, fmt.Errorf("write cluster vault key temp file: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath) // Best-effort cleanup after already-reported error.
		}
	}()
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return zero, fmt.Errorf("chmod cluster vault key temp file: %w", err)
	}
	if err := protectClusterSecretFile(tmpPath); err != nil {
		return zero, fmt.Errorf("protect cluster vault key temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return zero, fmt.Errorf("commit cluster vault key: %w", err)
	}
	_ = protectClusterSecretFile(path)
	committed = true
	return key, nil
}

func parseVaultKey(path string, raw []byte) ([winVaultKeySize]byte, error) {
	var key [winVaultKeySize]byte
	if len(raw) == winVaultKeySize {
		copy(key[:], raw)
		return key, nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) == winVaultKeySize*2 {
		decoded, err := hex.DecodeString(trimmed)
		if err == nil && len(decoded) == winVaultKeySize {
			copy(key[:], decoded)
			return key, nil
		}
	}
	return key, fmt.Errorf("cluster vault key %q must be 32 raw bytes or 64 hex characters", path)
}

// DeriveKey derives a deterministic 32-byte AES-256 key scoped to one OIDC
// issuer, node slug, and subject using HKDF-SHA256.
func (v *clusterVault) DeriveKey(issuer, slug, subject string) ([winVaultKeySize]byte, error) {
	var out [winVaultKeySize]byte
	if v == nil {
		return out, errors.New("cluster vault is nil")
	}
	if issuer == "" || slug == "" || subject == "" {
		return out, errors.New("issuer, slug, and subject are required")
	}
	salt := []byte(issuer + "\x00" + slug)
	derived, err := hkdf.Key(sha256.New, v.key[:], salt, winVaultKeyInfoPrefix+subject, winVaultKeySize)
	if err != nil {
		return out, fmt.Errorf("derive windows credential key: %w", err)
	}
	copy(out[:], derived)
	return out, nil
}

type winCredKeyResponse struct {
	Version int    `json:"v"`
	Subject string `json:"sub"`
	Slug    string `json:"slug"`
	Key     string `json:"key"`
}

// ServeCredKey returns the derived per-user, per-node AES-256 key as JSON.
func (v *clusterVault) ServeCredKey(w http.ResponseWriter, r *http.Request, issuer, slug, subject string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	key, err := v.DeriveKey(issuer, slug, subject)
	if err != nil {
		http.Error(w, "Credential key unavailable", http.StatusServiceUnavailable)
		return
	}
	payload, err := json.Marshal(winCredKeyResponse{
		Version: 1,
		Subject: subject,
		Slug:    slug,
		Key:     base64.StdEncoding.EncodeToString(key[:]),
	})
	if err != nil {
		http.Error(w, "Credential key unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload) // Best-effort HTTP response write after headers are committed.
}

func serveWindowsUnlockPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", windowsUnlockCSP)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(windowsUnlockHTML) // Best-effort HTTP response write after headers are committed.
}

func isWindowsAuthRoute(subPath string) bool {
	return subPath == winAuthStatusRoute || subPath == winAuthLoginRoute || subPath == winAuthLogoutRoute
}

// serveClusterWindowsGate handles coordinator-side Windows credential key
// requests, win-auth proxy pass-throughs, and the browser unlock gate page for
// Windows multi-user cluster nodes. It reports whether the request was handled.
func serveClusterWindowsGate(
	w http.ResponseWriter,
	r *http.Request,
	subPath string,
	isWindowsMultiUser, winUnlocked bool,
	vault *clusterVault,
	issuer, slug, subject string,
	proxyToNode func(),
) bool {
	if !isWindowsMultiUser {
		return false
	}
	if subPath == winCredKeyRoute {
		vault.ServeCredKey(w, r, issuer, slug, subject)
		return true
	}
	if isWindowsAuthRoute(subPath) {
		if proxyToNode == nil {
			http.Error(w, "Unavailable", http.StatusServiceUnavailable)
			return true
		}
		proxyToNode()
		return true
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (subPath == "/" || subPath == "/index.html") {
		if !winUnlocked || r.URL.Query().Get("reset_win_cred") == "1" {
			serveWindowsUnlockPage(w, r)
			return true
		}
	}
	return false
}

// winUnlockStatusWriter wraps an http.ResponseWriter to observe status codes
// (such as 200 on win-auth login and 428 on locked workspace requests) and
// optionally inspect the small JSON status body from /__webmux/win-auth/status.
type winUnlockStatusWriter struct {
	rw          http.ResponseWriter
	status      int
	wroteHeader bool
	captureBody bool
	body        bytes.Buffer
}

var (
	_ http.ResponseWriter = (*winUnlockStatusWriter)(nil)
	_ http.Flusher        = (*winUnlockStatusWriter)(nil)
)

func newWinUnlockStatusWriter(w http.ResponseWriter, subPath string) *winUnlockStatusWriter {
	return &winUnlockStatusWriter{
		rw:          w,
		captureBody: subPath == winAuthStatusRoute,
	}
}

func (w *winUnlockStatusWriter) Header() http.Header {
	return w.rw.Header()
}

func (w *winUnlockStatusWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.rw.WriteHeader(code)
}

func (w *winUnlockStatusWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	if w.captureBody && w.body.Len() < maxWinAuthStatusBytes {
		remain := maxWinAuthStatusBytes - w.body.Len()
		chunk := p
		if len(chunk) > remain {
			chunk = chunk[:remain]
		}
		_, _ = w.body.Write(chunk) // bytes.Buffer.Write always returns nil error.
	}
	return w.rw.Write(p)
}

func (w *winUnlockStatusWriter) Flush() {
	if flusher, ok := w.rw.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap exposes the underlying ResponseWriter for http.ResponseController.
func (w *winUnlockStatusWriter) Unwrap() http.ResponseWriter {
	return w.rw
}

// Status returns the captured HTTP status code, or 0 if nothing was written.
func (w *winUnlockStatusWriter) Status() int {
	return w.status
}

// UnlockedTransition inspects the captured status (and status response body for
// /__webmux/win-auth/status) to determine whether the coordinator should update
// its cached Windows unlock state for the current login and node.
func (w *winUnlockStatusWriter) UnlockedTransition(subPath, method string) (unlocked, changed bool) {
	if w.status == http.StatusPreconditionRequired {
		return false, true
	}
	if subPath == winAuthLogoutRoute && method == http.MethodPost &&
		w.status >= http.StatusOK && w.status < http.StatusMultipleChoices {
		return false, true
	}
	if subPath == winAuthLoginRoute && method == http.MethodPost && w.status == http.StatusOK {
		return true, true
	}
	if subPath == winAuthStatusRoute && method == http.MethodGet && w.status == http.StatusOK {
		if w.Header().Get("X-WebMux-Win-Unlocked") == "1" {
			return true, true
		}
		var parsed struct {
			Unlocked *bool `json:"unlocked"`
		}
		if err := json.Unmarshal(w.body.Bytes(), &parsed); err == nil && parsed.Unlocked != nil {
			return *parsed.Unlocked, true
		}
	}
	return false, false
}
