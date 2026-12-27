//go:build linux

package multigate

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEndpointIsolation(t *testing.T) {
	fixture, f := gatewayFixture(t, false)
	a := fixture.opt
	dial := a.WorkerDial
	a.WorkerDial = func(ctx context.Context, path string) (net.Conn, error) {
		conn, err := dial(ctx, path)
		if err != nil {
			return nil, err
		}
		client, proxy := net.Pipe()
		go func() {
			defer proxy.Close()
			defer conn.Close()
			req, err := http.ReadRequest(bufio.NewReader(proxy))
			if err != nil {
				return
			}
			if req.Host != "webmux.fixture.test" || req.Header.Get("Origin") != fixtureOrigin {
				t.Errorf("unexpected worker host or origin: %s %s", req.Host, req.Header.Get("Origin"))
			}
			req.Close = true
			if req.Write(conn) == nil {
				_, _ = io.Copy(proxy, conn)
			}
		}()
		return client, nil
	}
	a.BasePath = "/term"
	b := a
	b.Origin = "https://campus.example"
	c := b
	c.BasePath = "/term/local"
	g, h, err := NewEndpoints([]Options{a, b, c})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	hit := func(url, origin string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", url, nil)
		if origin == "" {
			r.Header.Set("Origin", "https://"+r.Host)
		} else {
			r.Header.Set("Origin", origin)
			r.Header.Set("Upgrade", "websocket")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", url, w.Code, want)
		}
		return w
	}
	loginAt := func(site Options) *http.Cookie {
		t.Helper()
		w := hit(site.Origin+site.BasePath+mount+"/callback", "", nil, 303)
		if w.Header().Get("Location") != site.BasePath+"/" {
			t.Fatal("wrong return path")
		}
		return w.Result().Cookies()[0]
	}
	ca, cb, cc := loginAt(a), loginAt(b), loginAt(c)
	for opt, cookie := range map[*Options]*http.Cookie{&a: ca, &b: cb, &c: cc} {
		if got := hit(opt.Origin+opt.BasePath+"/", "", cookie, 200).Body.String(); got != "alice" {
			t.Fatal(got)
		}
	}
	hit(a.Origin+"/term/", "", cb, 302)
	hit(b.Origin+"/term/", "", ca, 302)
	hit(a.Origin+"/term/ws/sessions", b.Origin, ca, 403)
	hit(b.Origin+"/terminal/", "", nil, 404)
	hit("https://unknown.example/term/", "", nil, 404)
	if err := g.Revoke(context.Background(), f.users["alice"]); err != nil {
		t.Fatal(err)
	}
	hit(b.Origin+"/term/", "", cb, 302)
	hit(c.Origin+"/term/local/", "", cc, 302)
	b.Origin = a.Origin
	b.BasePath = "/term/"
	if _, _, err := NewEndpoints([]Options{a, b}); err == nil {
		t.Fatal("accepted duplicate endpoint")
	}
	if _, _, err := NewEndpoints(nil); err == nil {
		t.Fatal("accepted empty endpoints")
	}
}
