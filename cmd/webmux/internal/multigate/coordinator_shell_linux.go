//go:build linux

package multigate

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"
)

//go:embed coordinator_fleet.html
var coordinatorFleetTemplate string

//go:embed coordinator_fleet.js
var coordinatorFleetScript string

const coordinatorFleetStyle = "*{box-sizing:border-box}body{margin:0;font:16px/1.45 system-ui,sans-serif;background:#f2f6fc;color:#14223a}main{width:min(40rem,calc(100% - 2rem));margin:clamp(2rem,7vh,5rem) auto;padding:clamp(1rem,5vw,2rem);background:#fff;border:1px solid #d9e4f3;border-radius:1rem}h1{font-size:clamp(1.25rem,4.5vw,1.75rem);margin:.3rem 0 1rem}h2{font-size:1.1rem}small,p{color:#485973}ul{list-style:none;padding:0;margin:1rem 0}li{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:.75rem;align-items:center;padding:.5rem 0}li span:first-child{overflow-wrap:anywhere}button{min-height:44px;margin:.25rem 0;text-align:left;border:1px solid #7fa5e8;border-radius:.55rem;background:#f1f6ff;color:#13356d;padding:.45rem .75rem;font:inherit}button:focus-visible{outline:3px solid #225bd0;outline-offset:2px}li span:last-child{font-size:.85rem;color:#455a75}#fleet-terminal button:disabled{opacity:.55;cursor:not-allowed}.fleet-terminal-output{height:19rem;min-height:12rem;background:#1b222c;margin:.65rem 0;padding:.4rem}.fleet-terminal-output:focus-within{outline:2px solid #4b75af}"

var coordinatorFleetPage = template.Must(template.New("coordinator-fleet").Parse(coordinatorFleetTemplate))

func cspSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// StatusPage is the dedicated coordinator's login or authenticated status
// document. It contains no terminal UI or node data at render time. The only
// Fleet data source is the separately authorized streaming POST.
func (f *FleetCoordinator) StatusPage() http.Handler {
	if f == nil || f.sessions == nil {
		return http.NotFoundHandler()
	}
	view := func(authenticated bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			base := f.sessions.base
			document := struct {
				Authenticated                                      bool
				AttachEnabled                                      bool
				TerminalModule, TerminalStyles, TerminalStyleNonce string
				Base, Login, Logout                                string
				Script                                             template.JS
				Style                                              template.CSS
			}{
				Authenticated: authenticated,
				Base:          base.URL(""), Login: base.URL(coordinatorMount + "/oidc"), Logout: base.URL(coordinatorMount + "/logout"),
				Style: template.CSS(coordinatorFleetStyle),
			}
			scriptPolicy := "'none'"
			stylePolicy := cspSHA(coordinatorFleetStyle)

			// The static login form posts locally, then OIDC redirects off origin.
			// Some browsers apply form-action to redirected navigation as well.
			formPolicy := ""
			if authenticated {
				// Both values are compile-artifact literals, never request or user input.
				document.Script = template.JS(coordinatorFleetScript)
				scriptPolicy = cspSHA(coordinatorFleetScript)
				formPolicy = "form-action 'self'; "
				if f.HasBrowserAssignments() {
					document.AttachEnabled = true
					document.TerminalModule = base.URL(fleetTerminalAssetsRoute + "ui.js")
					document.TerminalStyles = base.URL(fleetTerminalAssetsRoute + "xterm.css")
					scriptPolicy += " 'self'"
					document.TerminalStyleNonce = rand.Text()
					stylePolicy += " 'self' 'nonce-" + document.TerminalStyleNonce + "'"
				}
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; "+formPolicy+"frame-ancestors 'none'; connect-src 'self'; script-src "+scriptPolicy+"; style-src "+stylePolicy)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			// Native forms need a non-opaque Origin on same-origin POSTs.
			// Suppress cross-origin Referer; auth responses use no-referrer.
			w.Header().Set("Referrer-Policy", "same-origin")
			_ = coordinatorFleetPage.Execute(w, document)
		})
	}
	return f.browserPage(view(true), view(false))
}
