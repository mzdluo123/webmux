//go:build linux

package multigate

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

func TestFleetCompositionDisabledConfigurations(t *testing.T) {
	ctx := context.Background()
	if f, err := NewFleetCoordinator(ctx, FleetCoordinatorConfig{}); err == nil || f != nil {
		t.Fatal("default coordinator must not start")
	}
	if f, err := NewFleetCoordinator(ctx, FleetCoordinatorConfig{Enabled: true}); err == nil || f != nil {
		t.Fatal("trusted authorization dependencies must be present")
	}
	if f, err := NewFleetNode(FleetNodeConfig{}); err == nil || f != nil {
		t.Fatal("default node must not start")
	}
	if f, err := NewFleetNode(FleetNodeConfig{Enabled: true, LauncherSocket: "/tmp/launcher.sock"}); err == nil || f != nil {
		t.Fatal("noncanonical broker socket accepted")
	}
}

func TestFleetCompositionNativeSurface(t *testing.T) {
	service, cancel := context.WithCancel(context.Background())
	defer cancel()
	digest := sha256.Sum256([]byte("fixed non-secret test fixture"))
	fleet, err := multiregistry.NewPrivateFleet("/nested", []multiregistry.Enrollment{{Worker: multiregistry.Worker{ID: "node-a", Label: "A"}, ControlDigest: digest}})
	if err != nil {
		t.Fatal(err)
	}
	f := &FleetCoordinator{service: service, host: "fleet.example.test", native: fleet}
	for _, tc := range []struct {
		url    string
		status int
	}{
		{"https://fleet.example.test/nested/__webmux/fleet/control", http.StatusUnauthorized},
		{"https://fleet.example.test/nested/__webmux/fleet/data", http.StatusUnauthorized},
		{"https://fleet.example.test/nested/__webmux/coordinator/login", http.StatusNotFound},
		{"https://fleet.example.test/__webmux/fleet/control", http.StatusNotFound},
		{"https://other.example.test/nested/__webmux/fleet/control", http.StatusNotFound},
		{"http://fleet.example.test/nested/__webmux/fleet/control", http.StatusNotFound},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		w := httptest.NewRecorder()
		f.ServeNative(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: wanted %d, got %d", tc.url, tc.status, w.Code)
		}
	}
	cancel()
	r := httptest.NewRequest(http.MethodGet, "https://fleet.example.test/nested/__webmux/fleet/control", nil)
	w := httptest.NewRecorder()
	f.ServeNative(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatal("fleet remained exposed after lifetime canceled")
	}
}

func TestFleetCompositionFixedEndpointPair(t *testing.T) {
	key := sha256.Sum256([]byte("fixed non-secret test fixture"))
	credential := base64.RawURLEncoding.EncodeToString(key[:])
	worker, data, err := multiregistry.PrivateNodeEndpoints("https://fleet.example.test:443", "/nested", "node-a", credential)
	if err != nil {
		t.Fatal(err)
	}
	if worker.URL != "wss://fleet.example.test:443/nested/__webmux/fleet/control" || data != "wss://fleet.example.test:443/nested/__webmux/fleet/data" {
		t.Fatal("incorrect fixed pair")
	}
	for _, origin := range []string{"http://fleet.example.test", "https://fleet.example.test/#", "https://account@fleet.example.test", "https://fleet.example.test?x=1", "https://fleet.example.test/path"} {
		if _, _, err := multiregistry.PrivateNodeEndpoints(origin, "/nested", "node-a", credential); err == nil {
			t.Errorf("accepted invalid origin %s", origin)
		}
	}
	if _, _, err := multiregistry.PrivateNodeEndpoints("https://fleet.example.test", "/nested", "node-a", "bad-key"); err == nil {
		t.Fatal("accepted invalid node credential")
	}
}
