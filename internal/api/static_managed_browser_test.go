package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestManagedBrowserBundleOnlyServesKnownEmbeddedPayloadWithoutFallback(t *testing.T) {
	t.Parallel()
	const js = "export const fixture = true;"
	files, err := newStaticFiles(fstest.MapFS{
		"_app/immutable/chunks/fixture-a.js": {Data: []byte(js)},
		"index.html":                         {Data: []byte("private fixture document")},
		"_app/immutable/assets/user.html":    {Data: []byte("not an approved static class")},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveManagedBundle(w, r, files)
	}))
	defer srv.Close()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/_app/immutable/chunks/fixture-a.js", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(resp.Body)
		if closeErr := resp.Body.Close(); readErr != nil || closeErr != nil {
			t.Fatalf("read/close response: %v / %v", readErr, closeErr)
		}
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" ||
			resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
			resp.Header.Get("Set-Cookie") != "" || method == http.MethodGet && string(body) != js ||
			method == http.MethodHead && len(body) != 0 {
			t.Fatalf("unexpected managed bundle result: %d headers=%v", resp.StatusCode, resp.Header)
		}
	}
	for _, route := range []string{"/", "/index.html", "/_app/immutable/assets/user.html", "/_app/immutable/chunks/missing.js", "/_app/immutable/chunks%2ffixture-a.js"} {
		record := httptest.NewRecorder()
		serveManagedBundle(record, httptest.NewRequest(http.MethodGet, route, nil), files)
		if record.Code != 404 {
			t.Errorf("path %q routed outside known immutable payloads: %d", route, record.Code)
		}
	}
}
