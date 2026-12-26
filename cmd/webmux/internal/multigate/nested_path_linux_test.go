//go:build linux

package multigate

import (
	"net/http"
	"strings"
	"testing"
)

func TestNestedOIDCOnlyRedirect(t *testing.T) {
	original, _ := gatewayFixture(t, false)
	options := original.opt
	options.BasePath = "/terminals/node-a"
	gateway, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	start := request(gateway, "GET", options.BasePath+"/", "", "", "127.0.0.1:1234", nil)
	if start.Code != http.StatusSeeOther || start.Header().Get("Location") != options.BasePath+mount+"/oidc" {
		t.Fatalf("unexpected OIDC redirect: %d %s", start.Code, start.Header().Get("Location"))
	}
}

func TestNestedGatewayHTTPAuth(t *testing.T) {
	original, _ := gatewayFixture(t, true)
	options := original.opt
	options.BasePath = "/lab/terminal/"
	gateway, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	const base = "/lab/terminal"
	const addr = "127.0.0.1:9876"
	get := func(p string) int { return request(gateway, "GET", p, "", "", addr, nil).Code }
	for _, p := range []string{"/", "/lab/terminal-extra/", "/lab/terminal/%2e%2e/", "/lab%2fterminal/", "/lab/terminal/%5c", "/lab/terminal/a/../"} {
		if got := get(p); got != 404 {
			t.Errorf("unexpected %d for %s", got, p)
		}
	}
	slash := request(gateway, "GET", base+"?n=1", "", "", addr, nil)
	if slash.Code != 308 || slash.Header().Get("Location") != base+"/?n=1" {
		t.Fatalf("mount redirect: %d %s", slash.Code, slash.Header().Get("Location"))
	}
	start := request(gateway, "GET", base+"/", "", "", addr, nil)
	if start.Code != 303 || start.Header().Get("Location") != base+mount+"/login" {
		t.Fatalf("login redirect: %d %s", start.Code, start.Header().Get("Location"))
	}
	login := request(gateway, "GET", base+mount+"/login", "", "", addr, nil)
	for _, fragment := range []string{base + mount + "/login.js", base + mount + "/login.css", base + mount + "/oidc", base + mount + "/password"} {
		if !strings.Contains(login.Body.String(), fragment) {
			t.Errorf("missing login path %s", fragment)
		}
	}
	if get(base+mount+"/login.css") != 200 || get(base+mount+"/login.js") != 200 {
		t.Fatal("nested login assets unavailable")
	}
	authenticated := request(gateway, "POST", base+mount+"/password", "username=alice&password=fixture", fixtureOrigin, addr, nil)
	if authenticated.Code != 303 || authenticated.Header().Get("Location") != base+"/" {
		t.Fatalf("password result %d %s", authenticated.Code, authenticated.Header().Get("Location"))
	}
	cookies := authenticated.Result().Cookies()
	if len(cookies) != 1 || !strings.HasPrefix(cookies[0].Name, "__Secure-") || cookies[0].Path != base+"/" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookie settings")
	}
	c := cookies[0]
	if request(gateway, "GET", base+"/api/auth/status", "", "", addr, c).Code != 200 {
		t.Fatal("status authorization failed")
	}
	if request(original, "GET", "/api/auth/status", "", "", addr, c).Code != 401 {
		t.Fatal("nested cookie authorized root app")
	}
	if got := request(gateway, "POST", base+mount+"/logout", "", fixtureOrigin, addr, c); got.Code != 303 || got.Header().Get("Location") != base+mount+"/login" || len(got.Result().Cookies()) != 1 || got.Result().Cookies()[0].Path != c.Path || got.Result().Cookies()[0].MaxAge != -1 {
		t.Fatalf("logout: %d", got.Code)
	}
	if request(gateway, "GET", base+"/api/auth/status", "", "", addr, c).Code != 401 {
		t.Fatal("logout cookie remained active")
	}
}
