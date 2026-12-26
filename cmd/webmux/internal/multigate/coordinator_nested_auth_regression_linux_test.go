//go:build linux

package multigate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/rainchan/webmux/internal/webbase"
)

func TestCoordinatorBrowserAuthPrefixAndExactOrigin(t *testing.T) {
	origin, _ := url.Parse("https://fixture.test")
	for _, path := range []string{"", "/lab/remote"} {
		t.Run("base="+path, func(t *testing.T) {
			base, err := webbase.Parse(path)
			if err != nil {
				t.Fatal(err)
			}
			request := func(method, path string) *http.Request {
				req := httptest.NewRequest(method, origin.String()+path, nil)
				req.URL.Scheme, req.URL.Host = "", "" // net/http server origin-form target
				return req
			}
			f := &FleetCoordinator{service: context.Background(), host: origin.Host}
			f.sessions = newCoordinatorSessions(f.service, origin, base, &OIDCClient{})
			h := f.DeploymentHandler(FleetCoordinatorBrowser{Page: f.StatusPage()})
			page := httptest.NewRecorder()
			h.ServeHTTP(page, request(http.MethodGet, base.URL("/")))
			if page.Code != http.StatusOK || page.Header().Get("Referrer-Policy") != "same-origin" {
				t.Fatalf("login document response %d, referrer policy %q", page.Code, page.Header().Get("Referrer-Policy"))
			}
			for _, tc := range []struct {
				site   string
				status int
			}{{origin.String(), http.StatusNoContent}, {"null", http.StatusNotFound}, {"https://other.test", http.StatusNotFound}} {
				req := request(http.MethodPost, base.URL(coordinatorMount+"/logout"))
				req.Header.Set("Origin", tc.site)
				req.Header.Set("Sec-Fetch-Site", "same-origin")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != tc.status || w.Header().Get("Referrer-Policy") != "no-referrer" {
					t.Fatalf("origin %q got %d and %q", tc.site, w.Code, w.Header().Get("Referrer-Policy"))
				}
			}
		})
	}
}
