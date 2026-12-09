package featureapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rainchan/webmux/internal/transport"
)

func TestTrustedHostForwardPrefixSecurity(t *testing.T) {
	t.Parallel()

	pub := &transport.PublicOrigins{}
	pub.Set("tunnel", "https://tunnel.example.com")
	srv := &Server{Deps: Deps{Public: pub}}

	newReq := func(remoteAddr, host, prefix string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7682/forward/5173/", nil)
		req.RemoteAddr = remoteAddr
		req.Host = host
		if prefix != "" {
			req.Header.Set(hostForwardPrefixHdr, prefix)
		}
		return req
	}

	// Valid direct loopback aggregator request.
	if got := srv.trustedHostForwardPrefix(newReq("127.0.0.1:54321", "127.0.0.1:7682", "/hosts/wsl")); got != "/hosts/wsl" {
		t.Fatalf("trusted loopback request = %q, want /hosts/wsl", got)
	}
	if got := srv.trustedHostForwardPrefix(newReq("[::1]:54321", "localhost:7682", "/hosts/wsl_2")); got != "/hosts/wsl_2" {
		t.Fatalf("trusted IPv6/localhost request = %q, want /hosts/wsl_2", got)
	}

	// Official Relay arrives on loopback but carries TrustedRelayContext: reject.
	relayReq := newReq("127.0.0.1:54321", "127.0.0.1:7682", "/hosts/wsl")
	relayReq = relayReq.WithContext(transport.TrustedRelayContext(context.Background()))
	if got := srv.trustedHostForwardPrefix(relayReq); got != "" {
		t.Fatalf("Relay request accepted host prefix %q, want empty", got)
	}

	// Tunnel/Tailscale public origin arrives on loopback: reject.
	if got := srv.trustedHostForwardPrefix(newReq("127.0.0.1:54321", "tunnel.example.com", "/hosts/wsl")); got != "" {
		t.Fatalf("public origin request accepted host prefix %q, want empty", got)
	}

	// Non-loopback Host header: reject.
	if got := srv.trustedHostForwardPrefix(newReq("127.0.0.1:54321", "192.168.1.10:7682", "/hosts/wsl")); got != "" {
		t.Fatalf("non-loopback Host accepted host prefix %q, want empty", got)
	}

	// Non-loopback RemoteAddr: reject.
	if got := srv.trustedHostForwardPrefix(newReq("192.168.1.50:54321", "127.0.0.1:7682", "/hosts/wsl")); got != "" {
		t.Fatalf("non-loopback RemoteAddr accepted host prefix %q, want empty", got)
	}

	// Inbound X-Forwarded-* or Forwarded header (intermediate reverse proxy): reject.
	xfReq := newReq("127.0.0.1:54321", "127.0.0.1:7682", "/hosts/wsl")
	xfReq.Header.Set("X-Forwarded-For", "203.0.113.5")
	if got := srv.trustedHostForwardPrefix(xfReq); got != "" {
		t.Fatalf("X-Forwarded-For request accepted host prefix %q, want empty", got)
	}
	fwdReq := newReq("127.0.0.1:54321", "127.0.0.1:7682", "/hosts/wsl")
	fwdReq.Header.Set("Forwarded", "for=203.0.113.5")
	if got := srv.trustedHostForwardPrefix(fwdReq); got != "" {
		t.Fatalf("Forwarded request accepted host prefix %q, want empty", got)
	}

	// Reserved local ID or malformed prefix: reject.
	for _, bad := range []string{"/hosts/local", "/hosts/LOCAL", "/hosts/bad/id", "/other/wsl"} {
		if got := srv.trustedHostForwardPrefix(newReq("127.0.0.1:54321", "127.0.0.1:7682", bad)); got != "" {
			t.Fatalf("malformed/reserved prefix %q accepted as %q, want empty", bad, got)
		}
	}
}

func TestRewriteLocationNoDoublePrefix(t *testing.T) {
	t.Parallel()

	const (
		port         = 5173
		prefix       = "/forward/5173"
		publicPrefix = "/hosts/wsl/forward/5173"
	)

	cases := []struct {
		name  string
		in    string
		strip bool
		want  string
	}{
		{
			name:  "strip prefixes plain root-relative redirect",
			in:    "/login",
			strip: true,
			want:  "/forward/5173/login",
		},
		{
			name:  "strip does not double-prefix when upstream honored X-Forwarded-Prefix",
			in:    "/hosts/wsl/forward/5173/login",
			strip: true,
			want:  "/hosts/wsl/forward/5173/login",
		},
		{
			name:  "strip maps absolute localhost URL with publicPrefix without doubling",
			in:    "http://localhost:5173/hosts/wsl/forward/5173/login?next=1",
			strip: true,
			want:  "/hosts/wsl/forward/5173/login?next=1",
		},
		{
			name:  "keep preserves publicPrefix redirect",
			in:    "/hosts/wsl/forward/5173/dashboard",
			strip: false,
			want:  "/hosts/wsl/forward/5173/dashboard",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewriteLocation(tc.in, port, prefix, publicPrefix, tc.strip); got != tc.want {
				t.Fatalf("rewriteLocation(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
