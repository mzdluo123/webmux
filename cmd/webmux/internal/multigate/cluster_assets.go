//go:build linux || windows

package multigate

import (
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/rainchan/webmux/deploy"
)

const (
	clusterCatalogCSP          = "default-src 'self'; frame-ancestors 'none'; base-uri 'none'"
	maxClusterCatalogFileBytes = 4 << 20
	fallbackCatalogIconSVG     = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#111827"/><path d="M16 20l12 12-12 12M32 44h16" stroke="#38bdf8" stroke-width="5" stroke-linecap="round" stroke-linejoin="round" fill="none"/></svg>`
)

func isClusterCatalogSubresource(rel string) bool {
	return rel == "master.css" || rel == "servers.js" || rel == "icon.svg"
}

func isClusterCatalogAsset(rel string) bool {
	return rel == "" || rel == "index.html" || isClusterCatalogSubresource(rel)
}

func clusterCatalogContentType(name string) string {
	switch name {
	case "index.html":
		return "text/html; charset=utf-8"
	case "master.css":
		return "text/css; charset=utf-8"
	case "servers.js":
		return "text/javascript; charset=utf-8"
	case "icon.svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

func (c *clusterSite) serveCatalogAsset(w http.ResponseWriter, r *http.Request, rel string) {
	w.Header().Set("Content-Security-Policy", clusterCatalogCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	name := rel
	if name == "" {
		name = "index.html"
	}
	if !isClusterCatalogAsset(name) {
		http.NotFound(w, r)
		return
	}

	if c.cfg.Assets != "" {
		if data, ok := readRegularCatalogAsset(filepath.Join(c.cfg.Assets, name)); ok {
			writeCatalogBytes(w, r, clusterCatalogContentType(name), data)
			return
		}
	}

	if name == "icon.svg" {
		if c.cfg.Frontend != nil {
			iconReq := r.Clone(r.Context())
			iconReq.URL.Path = "/icon.svg"
			iconReq.URL.RawPath = ""
			c.cfg.Frontend.ServeHTTP(w, iconReq)
			return
		}
		writeCatalogBytes(w, r, clusterCatalogContentType(name), []byte(fallbackCatalogIconSVG))
		return
	}

	embedded, err := fs.ReadFile(deploy.MasterCatalogFS, "multi/master/"+name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeCatalogBytes(w, r, clusterCatalogContentType(name), embedded)
}

func readRegularCatalogAsset(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxClusterCatalogFileBytes {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, maxClusterCatalogFileBytes+1))
	if err != nil || int64(len(b)) > maxClusterCatalogFileBytes {
		return nil, false
	}
	return b, true
}

func writeCatalogBytes(w http.ResponseWriter, r *http.Request, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}
