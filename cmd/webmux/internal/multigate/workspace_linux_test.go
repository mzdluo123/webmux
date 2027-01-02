//go:build linux

package multigate

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestWorkspaceScope(t *testing.T) {
	cfg := FleetCoordinatorConfig{Enabled: true, BrowserAttach: true, OIDC: CoordinatorOptions{Issuer: "https://id.test"}, Enrollments: []multiregistry.Enrollment{{Worker: multiregistry.Worker{ID: "router"}}}}
	grant := FleetEnrollment{Issuer: cfg.OIDC.Issuer, Subject: "alice", Node: "router", Workspace: true, Grant: "admin"}
	legacy := FleetEnrollment{Issuer: cfg.OIDC.Issuer, Subject: "bob", Node: "router", Attach: true, Grant: "admin", Terminal: "workspace", Run: "run"}
	rules, err := buildFleetEnrollmentTable(cfg, []FleetEnrollment{grant, legacy})
	if err != nil {
		t.Fatal(err)
	}
	mixed, named := grant, grant
	mixed.Attach = true
	named.Terminal = "shell"
	for _, bad := range []FleetEnrollment{mixed, named} {
		if _, err := buildFleetEnrollmentTable(cfg, []FleetEnrollment{bad}); err == nil {
			t.Fatal("accepted mixed grants")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := rules.policy(false)(ctx, grant.Issuer, grant.Subject, multiregistry.AttachmentRequest{Node: "router", Terminal: "workspace"}); err == nil {
		t.Fatal("accepted terminal attach")
	}
	origin, _ := url.Parse("https://fleet.example")
	base, _ := webbase.Parse("/lab")
	sessions := newCoordinatorSessions(ctx, origin, base, nil)
	f := &FleetCoordinator{service: ctx, host: origin.Host, sessions: sessions, workspaceRules: rules.rows}
	h := f.DeploymentHandler(FleetCoordinatorBrowser{Frontend: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if webbase.FromRequest(r) != "/lab/nodes/router" || r.URL.Path != "/" {
			t.Error("incorrect prefix")
		}
		w.WriteHeader(http.StatusNoContent)
	})})
	for _, tc := range []struct {
		user, path, method, origin string
		want                       int
		bodySubstr                 string
	}{
		{"alice", "router/", http.MethodGet, "", http.StatusNoContent, ""},
		{"alice", "router/api/auth/status", http.MethodGet, "", http.StatusOK, `"state":"disabled","multiUser":true`},
		{"alice", "router/api/auth/status", http.MethodGet, "https://fleet.example", http.StatusOK, `"state":"disabled"`},
		{"alice", "router/api/auth/status", http.MethodGet, "https://evil.example", http.StatusForbidden, ""},
		{"bob", "router/api/auth/status", http.MethodGet, "", http.StatusNotFound, ""},
		{"", "router/api/auth/status", http.MethodGet, "", http.StatusNotFound, ""},
		{"bob", "router/", http.MethodGet, "", http.StatusNotFound, ""},
		{"alice", "other/", http.MethodGet, "", http.StatusNotFound, ""},
		{"alice", "router/api/auth", http.MethodGet, "", http.StatusNotFound, ""},
		{"alice", "router/api/sessions", http.MethodPost, "", http.StatusForbidden, ""},
		{"", "router/", http.MethodGet, "", http.StatusNotFound, ""},
	} {
		r := httptest.NewRequest(tc.method, "/lab/nodes/"+tc.path, nil)
		r.Host = origin.Host
		r.TLS = &tls.ConnectionState{}
		r.RemoteAddr = "192.0.2.30:3020"
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.user != "" {
			out := httptest.NewRecorder()
			if err := sessions.create(out, verifiedActor{issuer: grant.Issuer, subject: tc.user}, netip.MustParseAddr("192.0.2.30")); err != nil {
				t.Fatal(err)
			}
			r.AddCookie(out.Result().Cookies()[0])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.want {
			t.Errorf("%+v: got %d, want %d", tc, rec.Code, tc.want)
		}
		if tc.bodySubstr != "" && !strings.Contains(rec.Body.String(), tc.bodySubstr) {
			t.Errorf("%+v: body %q missing %q", tc, rec.Body.String(), tc.bodySubstr)
		}
	}
}
