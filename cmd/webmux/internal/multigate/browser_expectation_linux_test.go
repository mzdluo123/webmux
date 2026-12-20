//go:build linux

package multigate

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func browserTestPath(t *testing.T, g *Gateway, cookie *http.Cookie, target string) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, fixtureOrigin+"/", nil)
	r.AddCookie(cookie)
	_, s := g.session(r)
	if s == nil || s.browserExpected == "" {
		t.Fatal("authenticated browser test fixture lacks current label")
	}
	return target + "?" + url.Values{expectedBrowserQuery: {s.browserExpected}}.Encode()
}

func TestManagedBrowserExpectedSessionBeforeDataMutationAndLogout(t *testing.T) {
	g, f := gatewayFixture(t, true)
	a := login(t, g, "alice", "198.51.100.1:1")
	b := login(t, g, "bob", "198.51.100.1:1")
	const addr = "198.51.100.1:1"
	g.opt.Permitted = func(r *http.Request) bool {
		return r.URL.Path == "/api/sessions" || r.URL.Path == "/"
	}
	for _, route := range []struct{ method, path string }{
		{"GET", "/api/sessions"}, {"POST", "/api/sessions"}, {"PATCH", "/api/sessions"},
		{"POST", "/api/auth/logout"},
	} {
		if got := request(g, route.method, route.path, "", fixtureOrigin, addr, b); got.Code != 409 {
			t.Fatalf("managed request without label: %s %s: %d", route.method, route.path, got.Code)
		}
		stale := browserTestPath(t, g, a, route.path)
		if got := request(g, route.method, stale, "", fixtureOrigin, addr, b); got.Code != 409 {
			t.Fatalf("stale same-profile document request was not rejected: %s %s: %d", route.method, route.path, got.Code)
		}
		if got := request(g, route.method, stale, "", fixtureOrigin, addr, nil); got.Code != 401 && !(route.path == "/api/auth/logout" && got.Code == 204) {
			t.Fatalf("label replaced cookie authentication: %s %s: %d", route.method, route.path, got.Code)
		}
	}
	path := browserTestPath(t, g, b, "/api/sessions")
	if got := request(g, "POST", path, "", fixtureOrigin, addr, b); got.Code != 200 || got.Body.String() != "bob" {
		t.Fatalf("current tab lost managed session: %d", got.Code)
	}
	logout := browserTestPath(t, g, b, "/api/auth/logout")
	if got := request(g, "POST", logout, "", fixtureOrigin, addr, b); got.Code != 204 || f.stops != 0 {
		t.Fatalf("current tab logout changed unmanaged lifecycle: %d stops=%d", got.Code, f.stops)
	}
}

func TestManagedBrowserWebSocketRequiresOneCurrentLabel(t *testing.T) {
	t.Parallel()
	scope := encodeBrowserScope(make([]byte, 32))
	r := httptest.NewRequest("GET", fixtureOrigin+"/ws/s/fixture?compress=1&"+expectedBrowserQuery+"="+scope, nil)
	if !needsBrowserExpectation(r, true) {
		t.Fatal("WebSocket missed the authenticated browser gate")
	}
	pinned, ok := requireBrowserExpectation(r, scope)
	if !ok || pinned.URL.RawQuery != "compress=1" {
		t.Fatal("approved WebSocket did not preserve only its stock query")
	}
	dupe := httptest.NewRequest("GET", r.URL.String()+"&"+expectedBrowserQuery+"="+scope, nil)
	if _, ok := requireBrowserExpectation(dupe, scope); ok {
		t.Fatal("ambiguous request label accepted")
	}
}

func TestManagedBrowserOnlyAllowsImmutableStaticBundleClasses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		p  string
		ok bool
	}{
		{"/_app/immutable/entry/start.BjTcDRIq.js", true},
		{"/_app/immutable/chunks/client-3gqFvjPV.js", true},
		{"/_app/immutable/assets/0.BSi2jbiU.css", true},
		{"/_app/immutable/entry/actor-file.html", false},
		{"/_app/immutable/user/foo.js", false},
		{"/_app/immutable/assets/../../runtime.js", false},
	} {
		got := TerminalRoutes(httptest.NewRequest(http.MethodGet, fixtureOrigin+tc.p, nil))
		if got != tc.ok {
			t.Errorf("bundle path %q: got %t, want %t", tc.p, got, tc.ok)
		}
	}
}
