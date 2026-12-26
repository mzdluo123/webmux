package api

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/webbase"
)

func TestMountedEmbeddedBrowserEntry(t *testing.T) {
	prefix, err := webbase.Parse("/lab/terminal/")
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{}
	for _, tc := range []struct {
		prefix webbase.Prefix
		root   string
	}{{prefix, "/lab/terminal/"}, {"", "/"}} {
		handler := tc.prefix.Handler(http.HandlerFunc(server.static))
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest("GET", tc.root, nil))
		expected := string(tc.prefix)
		html := r.Body.String()
		if r.Code != 200 || !strings.Contains(html, `base: "`+expected+`"`) ||
			!strings.Contains(html, `name="webmux-base-path" content="`+expected+`"`) {
			t.Fatalf("entry not mounted at %s; status=%d", tc.root, r.Code)
		}
		manifest := httptest.NewRecorder()
		handler.ServeHTTP(manifest, httptest.NewRequest("GET", tc.root+"manifest.webmanifest", nil))
		if manifest.Code != 200 || !strings.Contains(manifest.Body.String(), `"scope": "`+tc.root+`"`) {
			t.Fatalf("manifest scope not mounted at %s", tc.root)
		}
		m := regexp.MustCompile(`import\("([^"]+)"\)`).FindStringSubmatch(html)
		if len(m) != 2 || !strings.HasPrefix(m[1], expected+"/_app/") {
			t.Fatalf("missing mounted import at %s", tc.root)
		}
		asset := httptest.NewRecorder()
		handler.ServeHTTP(asset, httptest.NewRequest("GET", m[1], nil))
		if asset.Code != 200 || !strings.Contains(asset.Header().Get("Content-Type"), "javascript") {
			t.Fatalf("import not served at %s: %d", m[1], asset.Code)
		}
	}
}
