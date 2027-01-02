//go:build linux

package multigate

import (
	"embed"
	"html/template"
	"net/http"
)

//go:embed login.html login.css login.js
var loginFiles embed.FS
var loginTemplate = template.Must(template.ParseFS(loginFiles, "login.html"))

func (g *Gateway) page(w http.ResponseWriter, status int, message string) {
	g.pageWithBase(w, status, message, string(g.base), g.base != "")
}

func (g *Gateway) pageWithBase(w http.ResponseWriter, status int, message, base string, sameOriginReferrer bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	referrer := "no-referrer"
	// An actual browser submitting from a no-referrer page can send Origin:null.
	// Keep the exact Origin gate for the nested form without disclosing cross-site referrers.
	if sameOriginReferrer {
		referrer = "same-origin"
	}
	w.Header().Set("Referrer-Policy", referrer)
	w.WriteHeader(status)
	_ = loginTemplate.Execute(w, struct {
		Password, SSO bool
		Error         string
		Base          string
	}{g.opt.Password, g.opt.OIDC != nil, message, base})
}
func serveLoginAsset(w http.ResponseWriter, r *http.Request) bool {
	var name, ctype string
	switch r.URL.Path {
	case mount + "/login.css":
		name, ctype = "login.css", "text/css; charset=utf-8"
	case mount + "/login.js":
		name, ctype = "login.js", "text/javascript; charset=utf-8"
	default:
		return false
	}
	data, e := loginFiles.ReadFile(name)
	if e != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(data)
	return true
}
