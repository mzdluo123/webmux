//go:build linux || windows

package multigate

import (
	"net/http"
	"net/url"
	"testing"
)

func TestTerminalRoutesAllowsStaticReads(t *testing.T) {
	paths := []string{
		"/s/abcd2345",
		"/_app/immutable/chunks/index.abc123.js",
		"/_app/immutable/chunks/vendor/nested.abc123.mjs",
		"/_app/immutable/entry/start.def456.js",
		"/_app/immutable/entry/nested/boot.def456.mjs",
		"/_app/immutable/assets/app.ghi789.css",
		"/_app/immutable/assets/fonts/nested.ghi789.woff2",
		"/fonts/terminal.woff2",
		"/fonts/nested/fallback.ttf",
		"/_app/version.json",
		"/manifest.webmanifest",
		"/icon-maskable-512.png",
		"/icon-maskable.svg",
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range paths {
			t.Run(method+" "+path, func(t *testing.T) {
				r := &http.Request{Method: method, URL: &url.URL{Path: path}}
				if !TerminalRoutes(r) {
					t.Fatalf("TerminalRoutes denied %s %s", method, path)
				}
			})
		}
	}
}

func TestTerminalRoutesDeniesUnreviewedAssetsAndEndpoints(t *testing.T) {
	forbidden := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/_app/immutable/chunks/index.abc123.js"},
		{http.MethodPost, "/_app/version.json"},
		{http.MethodPost, "/s/abcd2345"},
		{http.MethodGet, "/s/abcd2345/extra"},
		{http.MethodGet, "/s/invalid0"},
		{http.MethodPost, "/manifest.webmanifest"},
		{http.MethodPost, "/icon-maskable-512.png"},
		{http.MethodGet, "/service-worker.js"},
		{http.MethodHead, "/service-worker.js"},
		{http.MethodGet, "/sw.js"},
		{http.MethodGet, "/_app/immutable/chunks/../entry/start.js"},
		{http.MethodGet, "/fonts/../assets/font.woff2"},
		{http.MethodGet, "/_app/immutable/entry/start.html"},
		{http.MethodHead, "/fonts/custom.html"},
		{http.MethodGet, "/assets/app.html"},
		{http.MethodGet, "/api/files"},
		{http.MethodGet, "/api/preview"},
		{http.MethodGet, "/api/ports"},
		{http.MethodGet, "/api/admin"},
	}

	for _, tt := range forbidden {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			r := &http.Request{Method: tt.method, URL: &url.URL{Path: tt.path}}
			if TerminalRoutes(r) {
				t.Fatalf("TerminalRoutes allowed %s %s", tt.method, tt.path)
			}
		})
	}
}
