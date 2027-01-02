//go:build windows

package multigate

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
)

func TestWindowsVaultAndLabelsApplyProtectedDACL(t *testing.T) {
	dir := t.TempDir()
	vaultPath := filepath.Join(dir, "vault", "vault.key")
	if _, err := openClusterVault(vaultPath); err != nil {
		t.Fatalf("openClusterVault: %v", err)
	}
	for _, p := range []string{filepath.Dir(vaultPath), vaultPath} {
		ok, err := winnode.HasProtectedDACL(p)
		if err != nil || !ok {
			t.Fatalf("expected protected NTFS DACL on %s: ok=%v err=%v", p, ok, err)
		}
	}

	labelsPath := filepath.Join(dir, "catalog", "labels.json")
	login := &OIDCClient{base: "/webmux", opts: OIDCOptions{PublicOrigin: "https://example.org"}}
	alice := &clusterLogin{actor: verifiedActor{subject: "sub-alice", username: "alice"}, expires: time.Now().Add(time.Hour)}
	site := &clusterSite{
		clusterState: &clusterState{
			cfg: ClusterConfig{Labels: labelsPath},
			nodes: map[string]*clusterNode{
				"win-1": {platform: "windows", mode: clusterModeSingleUser, grant: "workspace"},
			},
			rules: map[string]map[string]ClusterRule{
				"sub-alice": {"win-1": {Subject: "sub-alice", Node: "win-1", Admin: true}},
			},
			labels: map[string]clusterLabel{},
		},
		host:     "example.org",
		sessions: map[string]*clusterLogin{"alice": alice},
		login:    login,
	}

	r := httptest.NewRequest(http.MethodPut, "https://example.org/webmux/api/servers/win-1", strings.NewReader(`{"label":"Win Node 1","tags":"win","description":"test"}`))
	r.AddCookie(login.base.Cookie(clusterCookie, "alice", 300))
	r.Header.Set("Origin", "https://example.org")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	site.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT label status = %d: %s", w.Code, w.Body.String())
	}
	for _, p := range []string{filepath.Dir(labelsPath), labelsPath} {
		ok, err := winnode.HasProtectedDACL(p)
		if err != nil || !ok {
			t.Fatalf("expected protected NTFS DACL on %s: ok=%v err=%v", p, ok, err)
		}
	}
}
