//go:build linux

package multigate

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestFleetPresenceHTTPScopesStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	closed := make(chan struct{})
	var host string
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveFleetPresence(w, r, host, func(request *http.Request) (<-chan []multiregistry.FleetPresence, error) {
			if request.Header.Get("Origin") != "https://fixture.invalid" || request.Header.Get("Cookie") != "fixture=yes" {
				return nil, errors.New("unauthorized fixture")
			}
			events := make(chan []multiregistry.FleetPresence, 2)
			events <- nil
			events <- []multiregistry.FleetPresence{{ID: "opaque", Label: "课程节点", Status: "online"}}
			go func() {
				<-request.Context().Done()
				close(events)
				close(closed)
			}()
			return events, nil
		})
	}))
	host = s.Listener.Addr().String()
	s.StartTLS()
	defer s.Close()
	req := func(method, path string, valid bool) *http.Response {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, method, s.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if valid {
			r.Header.Set("Origin", "https://fixture.invalid")
			r.Header.Set("Cookie", "fixture=yes")
		}
		resp, err := s.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	for _, item := range []struct{ method, path string }{
		{http.MethodGet, FleetPresenceRoute},
		{http.MethodPost, "/lab/terminal" + FleetPresenceRoute},
		{http.MethodPost, FleetPresenceRoute + "?x=y"},
	} {
		resp := req(item.method, item.path, true)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("unregistered route/method/query returned %d", resp.StatusCode)
		}
	}
	denied := req(http.MethodPost, FleetPresenceRoute, false)
	denied.Body.Close()
	if denied.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthorized status = %d", denied.StatusCode)
	}
	stream := req(http.MethodPost, FleetPresenceRoute, true)
	defer stream.Body.Close()
	if stream.StatusCode != http.StatusOK || stream.Header.Get("Content-Type") != "text/event-stream; charset=utf-8" ||
		stream.Header.Get("Cache-Control") != "no-store, no-transform" {
		t.Fatalf("invalid stream: %v", stream)
	}
	want := ": connected\n\nevent: snapshot\ndata: []\n\nevent: snapshot\ndata: [{\"id\":\"opaque\",\"label\":\"课程节点\",\"status\":\"online\"}]\n\n"
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(bufio.NewReader(stream.Body), buf); err != nil || string(buf) != want {
		t.Fatalf("invalid wire: %q %v", buf, err)
	}
	cancel()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("stream cancellation did not release auth subscription")
	}
}

func TestBrowserPageMissingSessionDoesNotServeShell(t *testing.T) {
	called := false
	shell := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })
	origin, _ := url.Parse("https://fixture.invalid")
	f := &FleetCoordinator{host: origin.Host, sessions: &CoordinatorSessions{service: context.Background(), origin: origin}}
	for _, p := range []string{"/", "/lab/terminal/", "/?x=y"} {
		resp := httptest.NewRecorder()
		f.BrowserPage(shell).ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "https://fixture.invalid"+p, nil))
		if called || resp.Code == http.StatusOK || strings.Contains(resp.Body.String(), "shell") {
			t.Fatalf("served unauthorized shell at %s", p)
		}
	}
}

func TestBrowserPageRequiresCurrentSourceAndSession(t *testing.T) {
	origin, _ := url.Parse("https://fixture.invalid")
	prefix, _ := webbase.Parse("/lab/terminal")
	service, stop := context.WithCancel(context.Background())
	defer stop()
	c := newCoordinatorSessions(service, origin, prefix, nil)
	f := &FleetCoordinator{host: origin.Host, sessions: c}
	rec := httptest.NewRecorder()
	actor := verifiedActor{issuer: "https://identity.example", subject: "synthetic-user"}
	if err := c.create(rec, actor, netip.MustParseAddr("192.0.2.10")); err != nil {
		t.Fatal(err)
	}
	cookie := rec.Result().Cookies()[0]
	calls := 0
	page := f.BrowserPage(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, origin.String()+"/", nil)
	request.AddCookie(cookie)
	request.RemoteAddr = "192.0.2.11:10001"
	rejected := httptest.NewRecorder()
	page.ServeHTTP(rejected, request)
	if rejected.Code != 401 || calls != 0 {
		t.Fatalf("changed source obtained shell: status=%d calls=%d", rejected.Code, calls)
	}
	request.RemoteAddr = "192.0.2.10:10001"
	admitted := httptest.NewRecorder()
	page.ServeHTTP(admitted, request)
	if admitted.Code != 204 || calls != 1 || admitted.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("verified GET navigation lacked shell: status=%d calls=%d", admitted.Code, calls)
	}
	_, active := c.session(request)
	active.cancel()
	expired := httptest.NewRecorder()
	page.ServeHTTP(expired, request)
	if expired.Code != 401 || calls != 1 {
		t.Fatalf("revoked session obtained shell: status=%d calls=%d", expired.Code, calls)
	}
}

func TestStatusPageContainsOnlyAuthenticatedStatusOrOIDCLogin(t *testing.T) {
	origin, _ := url.Parse("https://fixture.invalid")
	base, _ := webbase.Parse("/lab/terminal")
	c := newCoordinatorSessions(context.Background(), origin, base, nil)
	f := &FleetCoordinator{host: origin.Host, sessions: c}
	in := httptest.NewRequest(http.MethodGet, origin.String()+"/", nil)
	in.RemoteAddr = "192.0.2.10:10001"
	guest := httptest.NewRecorder()
	f.StatusPage().ServeHTTP(guest, in)
	if guest.Code != 200 || !strings.Contains(guest.Body.String(), `action="/lab/terminal/__webmux/coordinator/oidc"`) ||
		strings.Contains(guest.Body.String(), "<script>") || strings.Contains(guest.Body.String(), `id="fleet"`) {
		t.Fatal("unauthenticated page should contain only fixed OIDC form")
	}
	issued := httptest.NewRecorder()
	if err := c.create(issued, verifiedActor{issuer: "https://identity.example", subject: "synthetic"}, netip.MustParseAddr("192.0.2.10")); err != nil {
		t.Fatal(err)
	}
	in.AddCookie(issued.Result().Cookies()[0])
	defer func() { _, session := c.session(in); session.cancel() }()
	auth := httptest.NewRecorder()
	f.StatusPage().ServeHTTP(auth, in)
	if auth.Code != 200 || !strings.Contains(auth.Body.String(), `data-base="/lab/terminal"`) ||
		!strings.Contains(auth.Body.String(), `action="/lab/terminal/__webmux/coordinator/logout"`) ||
		!strings.Contains(auth.Body.String(), "<script>"+coordinatorFleetScript+"</script>") ||
		!strings.Contains(auth.Header().Get("Content-Security-Policy"), "script-src "+cspSHA(coordinatorFleetScript)) ||
		strings.Contains(auth.Body.String(), "/select-existing") {
		t.Fatal("authenticated status shell changed embedded bundle/CSP or created a picker")
	}
}
