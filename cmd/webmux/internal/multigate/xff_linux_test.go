//go:build linux

package multigate

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestProxyAddressBoundaries(t *testing.T) {
	g, _ := gatewayFixture(t, true)
	g.opt.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("198.51.100.0/28"), netip.MustParsePrefix("2001:db8:1::/48")}
	for _, c := range []struct {
		name, remote string
		header       []string
		unix         bool
		want         string
	}{
		{"direct spoof ignored", "203.0.113.7:6800", []string{"203.0.113.88"}, false, "203.0.113.7"},
		{"loopback not trusted", "127.0.0.1:55", []string{"203.0.113.88"}, false, "127.0.0.1"},
		{"two proxied hops and client prefix ignored", "198.51.100.2:14", []string{"192.0.2.99, 203.0.113.8, 2001:db8:1::9"}, false, "203.0.113.8"},
		{"nearest is untrusted so stop", "198.51.100.2:14", []string{"203.0.113.8, 192.0.2.11"}, false, "192.0.2.11"},
		{"mapped IPv4 normalized", "[::ffff:198.51.100.2]:20", []string{"::ffff:203.0.113.8"}, false, "203.0.113.8"},
		{"verified Unix peer", "@", []string{"2001:db8:feed::10"}, true, "2001:db8:feed::10"},
		{"unverified Unix peer", "@", []string{"2001:db8:feed::10"}, false, ""},
		{"trusted missing", "198.51.100.2:14", nil, false, ""},
		{"duplicate header", "198.51.100.2:14", []string{"203.0.113.8", "203.0.113.10"}, false, ""},
		{"empty hop", "198.51.100.2:14", []string{"203.0.113.8, ,192.0.2.11"}, false, ""},
		{"invalid port syntax", "198.51.100.2:14", []string{"203.0.113.8:80"}, false, ""},
		{"zone ID rejected", "198.51.100.2:14", []string{"fe80::1%local"}, false, ""},
		{"too many hops", "198.51.100.2:14", []string{strings.Repeat("198.51.100.3,", 16) + "203.0.113.2"}, false, ""},
		{"all trusted rejected", "198.51.100.2:14", []string{"198.51.100.3, 2001:db8:1::9"}, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", fixtureOrigin+"/", nil)
			r.RemoteAddr = c.remote
			for _, h := range c.header {
				r.Header.Add("X-Forwarded-For", h)
			}
			if c.unix {
				r = r.WithContext(WithVerifiedUnixProxy(r.Context()))
			}
			got := g.clientAddr(r)
			if c.want == "" {
				if got.IsValid() {
					t.Fatalf("unexpected valid %v", got)
				}
				return
			}
			if got.String() != c.want {
				t.Fatalf("expected %q got %v", c.want, got)
			}
		})
	}
}
func TestInvalidProxyMetadataNeverStartsLogin(t *testing.T) {
	g, f := gatewayFixture(t, true)
	g.opt.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("198.51.100.0/28")}
	r := httptest.NewRequest("POST", fixtureOrigin+mount+"/password", strings.NewReader("username=alice&password=test"))
	r.RemoteAddr = "198.51.100.5:123"
	r.Header.Set("X-Forwarded-For", "not-an-ip")
	r.Header.Set("Origin", fixtureOrigin)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest || f.logins != 0 {
		t.Fatal("invalid forwarding reached launcher")
	}
}
