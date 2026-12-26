//go:build linux

package multigate

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/webbase"
)

func TestFleetBrowserAssignmentsAreOwnAndDefaultUnmounted(t *testing.T) {
	for _, prefix := range []string{"", "/lab/remote"} {
		t.Run("deployment"+prefix, func(t *testing.T) {
			life, cancel := context.WithCancel(context.Background())
			defer cancel()
			origin, _ := url.Parse("https://fleet.example")
			base, _ := webbase.Parse(prefix)
			sessions := newCoordinatorSessions(life, origin, base, nil)
			ip := netip.MustParseAddr("192.0.2.30")
			cookie := func(issuer, subject string) *http.Cookie {
				out := httptest.NewRecorder()
				if err := sessions.create(out, verifiedActor{issuer: issuer, subject: subject}, ip); err != nil {
					t.Fatal(err)
				}
				return out.Result().Cookies()[0]
			}
			alice, bob := cookie("https://issuer.example", "alice"), cookie("https://issuer.example", "bob")
			other := cookie("https://other.example", "alice")
			f := &FleetCoordinator{service: life, host: origin.Host, sessions: sessions,
				assignments: fleetOwnAssignments([]FleetEnrollment{
					{Issuer: "https://issuer.example", Subject: "alice", Node: "node-a", Terminal: "my-term", Run: "private-run", Grant: "private-grant", Attach: true, Select: true},
					{Issuer: "https://issuer.example", Subject: "alice", Node: "node-b", Terminal: "no-attach", Select: true},
					{Issuer: "https://issuer.example", Subject: "bob", Node: "node-b", Terminal: "other-term", Attach: true},
				}),
			}
			routes := FleetCoordinatorBrowser{Assignments: http.HandlerFunc(f.ServeBrowserAssignments)}
			request := func(routes FleetCoordinatorBrowser, target, method, from, src string, c *http.Cookie, body io.Reader) (int, string) {
				req := httptest.NewRequest(method, target, body)
				req.Host, req.TLS = origin.Host, &tls.ConnectionState{}
				req.Header.Set("Origin", from)
				req.Header.Set("X-Forwarded-For", "192.0.2.30")
				req.RemoteAddr = src + ":9999"
				if c != nil {
					req.AddCookie(c)
				}
				out := httptest.NewRecorder()
				f.DeploymentHandler(routes).ServeHTTP(out, req)
				return out.Code, strings.TrimSpace(out.Body.String())
			}
			path := base.URL(FleetAssignmentsRoute)
			if code, content := request(routes, path, "POST", origin.String(), ip.String(), alice, nil); code != 200 || content != `[{"node":"node-a","terminal":"my-term","canSelect":true}]` {
				t.Fatalf("wrong projection: %d %q", code, content)
			}
			if code, content := request(routes, path, "POST", origin.String(), ip.String(), bob, nil); code != 200 || content != `[{"node":"node-b","terminal":"other-term","canSelect":false}]` {
				t.Fatalf("wrong separate actor projection: %d %q", code, content)
			}
			if code, content := request(routes, path, "POST", origin.String(), ip.String(), other, nil); code != 200 || content != "[]" {
				t.Fatalf("cross-issuer projection: %d %q", code, content)
			}
			for _, v := range []struct {
				methods, target, from, ip string
				session                   *http.Cookie
				body                      io.Reader
				on                        bool
			}{
				{"GET", path, origin.String(), ip.String(), alice, nil, true},
				{"POST", path, "https://cross.example", ip.String(), alice, nil, true},
				{"POST", path, origin.String(), "192.0.2.31", alice, nil, true},
				{"POST", path, origin.String(), ip.String(), nil, nil, true},
				{"POST", path + "?extra=1", origin.String(), ip.String(), alice, nil, true},
				{"POST", path, origin.String(), ip.String(), alice, strings.NewReader("{}"), true},
				{"POST", path, origin.String(), ip.String(), alice, nil, false},
			} {
				mount := FleetCoordinatorBrowser{}
				if v.on {
					mount = routes
				}
				if code, _ := request(mount, v.target, v.methods, v.from, v.ip, v.session, v.body); code != 404 {
					t.Fatalf("incorrect negative status: %d", code)
				}
			}
			cancel()
			if code, _ := request(routes, path, "POST", origin.String(), ip.String(), alice, nil); code != 404 {
				t.Fatalf("cancel did not close endpoint: %d", code)
			}
		})
	}
}
