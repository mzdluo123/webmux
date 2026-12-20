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
	g.loginPage(w, status, message, false)
}

func (g *Gateway) loginPage(w http.ResponseWriter, status int, message string, signedOut bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	// Native Chromium can send Origin:null on form submissions from a
	// no-referrer document. Keep exact Origin checks and prohibit sending
	// referrers to a different origin at both root and mounted paths.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.WriteHeader(status)
	_ = loginTemplate.Execute(w, struct {
		Password, SSO bool
		Error         string
		Base          string
		SignedOut     bool
	}{g.opt.Password, g.opt.OIDC != nil, message, string(g.base), signedOut})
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
