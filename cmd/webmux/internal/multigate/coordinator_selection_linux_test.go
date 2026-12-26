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

func TestCoordinatorSelectionRequiresVerifiedSessionAndSeparatePolicy(t *testing.T) {
	service, stop := context.WithCancel(context.Background())
	defer stop()
	origin, _ := url.Parse("https://fleet.test")
	base, _ := webbase.Parse("/lab")
	c := newCoordinatorSessions(service, origin, base, nil)
	w := httptest.NewRecorder()
	if err := c.create(w, verifiedActor{issuer: "https://id.test", subject: "operator"}, netip.MustParseAddr("192.0.2.42")); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	calls := 0
	f := &FleetCoordinator{service: service, host: origin.Host, sessions: c,
		selection: func(_ context.Context, issuer, sub string, r multiregistry.AttachmentRequest) (multiregistry.TerminalBinding, error) {
			calls++
			if issuer != "https://id.test" || sub != "operator" || r.Node != "node-b" || r.Terminal != "term-b" {
				t.Fatal("unbound operator")
			}
			return multiregistry.TerminalBinding{}, multiregistry.ErrAttachment
		}}
	const body = `{"node":"node-b","terminal":"term-b"}`
	check := func(path, origin, remote, body string, session bool) {
		req := httptest.NewRequest(http.MethodPost, "https://fleet.test"+path, strings.NewReader(body))
		req.TLS = &tls.ConnectionState{}
		req.RemoteAddr = remote
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if session {
			req.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		f.ServeSelection(out, req)
		if out.Code != http.StatusNotFound {
			t.Fatalf("invalid or denied operation: %d", out.Code)
		}
	}
	path := "/lab" + coordinatorSelectionRoute
	check(path, "https://fleet.test", "192.0.2.42:5050", body, false)
	check(path, "https://evil.test", "192.0.2.42:5050", body, true)
	check(path, "https://fleet.test", "192.0.2.43:5050", body, true)
	check(coordinatorSelectionRoute, "https://fleet.test", "192.0.2.42:5050", body, true)
	check(path, "https://fleet.test", "192.0.2.42:5050", `{"node":"node-b","terminal":"term-b","uid":0}`, true)
	if calls != 0 {
		t.Fatal("unverified or untyped request reached operator policy")
	}
	check(path, "https://fleet.test", "192.0.2.42:5050", body, true)
	if calls != 1 {
		t.Fatal("verified operator didn't reach its separate policy")
	}
}
