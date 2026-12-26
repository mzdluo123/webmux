//go:build linux

package multigate

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestFleetDeploymentPolicySeparatesSelection(t *testing.T) {
	cfg := FleetCoordinatorConfig{Enabled: true, OIDC: CoordinatorOptions{Issuer: "https://id.test"}, Enrollments: []multiregistry.Enrollment{{Worker: multiregistry.Worker{ID: "node-a"}}, {Worker: multiregistry.Worker{ID: "node-b"}}}}
	rows := []FleetEnrollment{
		{Issuer: cfg.OIDC.Issuer, Subject: "reader", Node: "node-a", Terminal: "term", Run: "run-a", Grant: "read-grant", Attach: true},
		{Issuer: cfg.OIDC.Issuer, Subject: "operator", Node: "node-b", Terminal: "term", Run: "run-b", Grant: "select-grant", Select: true},
	}
	p, err := buildFleetEnrollmentTable(cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		issuer, sub, node string
		selectMode, allow bool
	}{
		{cfg.OIDC.Issuer, "reader", "node-a", false, true},
		{cfg.OIDC.Issuer, "reader", "node-a", true, false},
		{cfg.OIDC.Issuer, "operator", "node-b", false, false},
		{cfg.OIDC.Issuer, "operator", "node-b", true, true},
		{cfg.OIDC.Issuer, "operator", "node-a", true, false},
		{"https://other.test", "operator", "node-b", true, false},
	} {
		got, err := p.policy(tc.selectMode)(ctx, tc.issuer, tc.sub, multiregistry.AttachmentRequest{Node: tc.node, Terminal: "term"})
		if (err == nil) != tc.allow || (tc.allow && got.Worker != tc.node) {
			t.Fatalf("scope mismatch: %v %v", tc, err)
		}
	}
	if _, err := buildFleetEnrollmentTable(cfg, append(rows, rows[0])); err == nil {
		t.Fatal("ambiguous duplicate allowed")
	}
}

func TestFleetDeploymentMountCanonicalOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	origin, _ := url.Parse("https://fleet.test")
	base, _ := webbase.Parse("/lab")
	native, err := multiregistry.NewPrivateFleet("/lab", []multiregistry.Enrollment{{Worker: multiregistry.Worker{ID: "node-a", Label: "A"}, ControlDigest: sha256.Sum256([]byte("fixture"))}})
	if err != nil {
		t.Fatal(err)
	}
	f := &FleetCoordinator{service: ctx, host: origin.Host, native: native, sessions: newCoordinatorSessions(ctx, origin, base, nil)}
	presence := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != coordinatorMount+"/presence" || webbase.FromRequest(r) != base {
			t.Fatal("prefix was not stripped once")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	h := f.DeploymentHandler(FleetCoordinatorBrowser{Presence: presence})
	for _, tc := range []struct {
		method, url string
		code        int
	}{
		{"POST", "https://fleet.test/lab/__webmux/coordinator/presence", 204},
		{"POST", "https://fleet.test/lab/__webmux/coordinator/select-existing", 404},
		{"GET", "https://fleet.test/lab/__webmux/fleet/control", 401},
		{"GET", "https://fleet.test/lab/__webmux/fleet/data", 401},
		{"GET", "https://fleet.test/lab/__webmux/coordinator/presence", 404},
		{"POST", "https://fleet.test/__webmux/coordinator/presence", 404},
		{"POST", "https://other.test/lab/__webmux/coordinator/presence", 404},
		{"POST", "http://fleet.test/lab/__webmux/coordinator/presence", 404},
		{"POST", "https://fleet.test/lab/__webmux/coordinator/%70resence", 404},
	} {
		q := httptest.NewRequest(tc.method, strings.TrimPrefix(tc.url, "https://fleet.test"), nil)
		if strings.HasPrefix(tc.url, "https://fleet.test") {
			q.Host = origin.Host
			q.TLS = httptest.NewRequest(tc.method, tc.url, nil).TLS
		} else {
			q = httptest.NewRequest(tc.method, tc.url, nil)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != tc.code {
			t.Fatalf("%v got %d", tc, w.Code)
		}
	}
}
