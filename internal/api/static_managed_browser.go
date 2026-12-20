package api

import (
	"net/http"
	"strings"

	"github.com/rainchan/webmux/internal/webbase"
)

// ServeManagedBrowserBundle serves the exact embedded payload only after the
// ordinary gateway's existing cookie authorization and narrow route policy.
// It never routes to the worker, and never falls back to the SPA document.
func ServeManagedBrowserBundle(w http.ResponseWriter, r *http.Request) {
	if !managedBundleRead(r) {
		http.NotFound(w, r)
		return
	}
	files, err := loadStaticBuild()
	if err != nil {
		http.Error(w, "frontend build unavailable", http.StatusServiceUnavailable)
		return
	}
	serveManagedBundle(w, r, files)
}

func managedBundleRead(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.RawPath == "" && webbase.ManagedBundlePath(r.URL.Path)
}

func serveManagedBundle(w http.ResponseWriter, r *http.Request, files *staticFiles) {
	if !managedBundleRead(r) {
		http.NotFound(w, r)
		return
	}
	asset, err := files.get(strings.TrimPrefix(r.URL.Path, "/"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if asset.contentType != "" {
		w.Header().Set("Content-Type", asset.contentType)
	}
	asset.write(w, r)
}
