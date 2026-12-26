//go:build linux

package multigate

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestFleetBrowserAttachStrictHello(t *testing.T) {
	tag := strings.Repeat("A", 43)
	for _, tc := range []struct {
		s  string
		ok bool
	}{
		{`{"node":"a","terminal":"term-1","offset":"0"}`, true},
		{`{"node":"a","terminal":"term-1","offset":"18446744073709551615","resume":"` + tag + `"}`, true},
		{`{"node":"a","terminal":"term-1","offset":"1"}`, false},
		{`{"node":"a","terminal":"term-1","offset":"18446744073709551616","resume":"` + tag + `"}`, false},
		{`{"node":"a","terminal":"term-1","offset":2}`, false},
		{`{"node":"a","terminal":"term-1","offset":"01"}`, false},
		{`{"node":"a","node":"b","terminal":"term-1","offset":"0"}`, false},
		{`{"node":"a","terminal":"term-1","offset":"0","resume":null}`, false},
		{`{"node":"a","terminal":"term-1","offset":"0","source_ip":"192.0.2.1"}`, false},
		{`{"node":"a","terminal":"term-1","offset":"0","uid":0}`, false},
		{`{"node":"a","terminal":"term-1","offset":"0","generation":"raw"}`, false},
		{`{"node":"http://example.invalid","terminal":"term-1","offset":"0"}`, false},
		{`{"node":"a","terminal":"term-1","offset":"0"} {}`, false},
	} {
		if _, ok := parseFleetBrowserHello([]byte(tc.s)); ok != tc.ok {
			t.Fatalf("%s = %v", tc.s, ok)
		}
	}
}

func TestFleetBrowserResumeProofScopeAndConnectionCap(t *testing.T) {
	id := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	s := coordinatorSession{actor: verifiedActor{issuer: "https://issuer.example", subject: "a"}, sourceIP: netip.MustParseAddr("192.0.2.4"), expires: time.Now().Add(time.Hour)}
	b := multiregistry.TerminalBinding{Worker: "node", Principal: "principal", Terminal: "terminal", RunGeneration: "run"}
	ref := fleetResumeTag(id, s, b)
	if !fleetBrowserResume.MatchString(ref) || ref != fleetResumeTag(id, s, b) {
		t.Fatal("unstable proof")
	}
	for _, edit := range []func(*coordinatorSession, *multiregistry.TerminalBinding){
		func(s *coordinatorSession, _ *multiregistry.TerminalBinding) { s.actor.subject = "b" },
		func(s *coordinatorSession, _ *multiregistry.TerminalBinding) {
			s.sourceIP = netip.MustParseAddr("192.0.2.5")
		},
		func(s *coordinatorSession, _ *multiregistry.TerminalBinding) { s.expires = s.expires.Add(time.Second) },
		func(_ *coordinatorSession, b *multiregistry.TerminalBinding) { b.Worker = "other" },
		func(_ *coordinatorSession, b *multiregistry.TerminalBinding) { b.Terminal = "other" },
		func(_ *coordinatorSession, b *multiregistry.TerminalBinding) { b.RunGeneration = "other" },
	} {
		cs, cb := s, b
		edit(&cs, &cb)
		if fleetResumeTag(id, cs, cb) == ref {
			t.Fatal("unbound proof")
		}
	}
	another := append([]byte{1}, make([]byte, 31)...)
	if fleetResumeTag(base64.RawURLEncoding.EncodeToString(another), s, b) == ref {
		t.Fatal("session unbound")
	}
	limit := &fleetBrowserLimit{sessions: make(map[string]int)}
	a, ok := limit.acquire("a")
	if !ok {
		t.Fatal("initial connection")
	}
	bRelease, ok := limit.acquire("a")
	if !ok {
		t.Fatal("second connection")
	}
	if _, ok = limit.acquire("a"); ok {
		t.Fatal("unbounded connections")
	}
	bRelease()
	a()
	if limit.total != 0 || len(limit.sessions) != 0 {
		t.Fatal("connection counters leaked")
	}
}

func TestFleetBrowserAttachUnauthorizedCannotReachBinding(t *testing.T) {
	life, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var f *FleetCoordinator
	var h http.Handler
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Isolated documentation address standing in for TCP peer; only the XFF
		// spoof test below alters a request header, never production trust.
		r.RemoteAddr = "192.0.2.4:9999"
		h.ServeHTTP(w, r)
	}))
	origin, _ := url.Parse("https://" + ts.Listener.Addr().String())
	base, _ := webbase.Parse("/nested/terminal")
	sessions := newCoordinatorSessions(life, origin, base, nil)
	native, e := multiregistry.NewPrivateFleet("/nested/terminal", []multiregistry.Enrollment{{Worker: multiregistry.Worker{ID: "node", Label: "fixture"}, ControlDigest: [32]byte{1}}})
	if e != nil {
		t.Fatal(e)
	}
	called := make(chan struct{}, 2)
	f = &FleetCoordinator{service: life, host: origin.Host, native: native, sessions: sessions, binding: func(context.Context, string, string, multiregistry.AttachmentRequest) (multiregistry.TerminalBinding, error) {
		called <- struct{}{}
		return multiregistry.TerminalBinding{}, multiregistry.ErrAttachment
	}}
	h = f.DeploymentHandler(FleetCoordinatorBrowser{Attach: f.BrowserAttachment()})
	ts.StartTLS()
	defer ts.Close()
	makeCookie := func(source string) *http.Cookie {
		out := httptest.NewRecorder()
		if e := sessions.create(out, verifiedActor{issuer: "https://issuer.invalid", subject: "fixture"}, netip.MustParseAddr(source)); e != nil {
			t.Fatal(e)
		}
		return out.Result().Cookies()[0]
	}
	owned := makeCookie("192.0.2.4")
	wrong := makeCookie("192.0.2.5")
	endpoint := "wss://" + origin.Host + "/nested/terminal" + FleetAttachRoute
	open := func(endpoint, from string, cookie *http.Cookie) (*websocket.Conn, *http.Response, error) {
		hdr := http.Header{"Origin": {from}, "Sec-Fetch-Site": {"same-origin"}, "X-Forwarded-For": {"192.0.2.5"}}
		if cookie != nil {
			hdr.Set("Cookie", cookie.Name+"="+cookie.Value)
		}
		return websocket.Dial(life, endpoint, &websocket.DialOptions{HTTPClient: ts.Client(), HTTPHeader: hdr, Subprotocols: []string{fleetAttachProtocol}})
	}
	for _, v := range []struct {
		target, origin string
		cookie         *http.Cookie
	}{
		{endpoint, origin.String(), nil},
		{endpoint, "https://other.invalid", owned},
		{endpoint, origin.String(), wrong},
		{endpoint + "?terminal=secret", origin.String(), owned},
		{"wss://" + origin.Host + FleetAttachRoute, origin.String(), owned},
	} {
		conn, resp, err := open(v.target, v.origin, v.cookie)
		if conn != nil {
			conn.CloseNow()
		}
		if err == nil || resp == nil || (resp.StatusCode != 404 && resp.StatusCode != 403) {
			t.Fatalf("unexpected denial %v %v", resp, err)
		}
	}
	if len(called) != 0 {
		t.Fatal("unauthorized request reached binding")
	}
	conn, _, err := open(endpoint, origin.String(), owned)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err = conn.Write(life, websocket.MessageText, []byte(`{"node":"node","terminal":"not-enrolled","offset":"0"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err = conn.Read(life); err == nil {
		t.Fatal("unauthorized terminal was attached")
	}
	select {
	case <-called:
	default:
		t.Fatal("valid session did not independently authorize target")
	}
}
