//go:build linux

package multigate

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/webbase"
)

func (g *Gateway) passOrigin(r *http.Request) bool {
	x := r.Header.Values("Origin")
	return len(x) == 1 && x[0] == g.opt.Origin
}
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.base != "" && !strings.EqualFold(r.Host, g.gateOrigin.Host) {
		http.NotFound(w, r)
		return
	}
	g.mounted.ServeHTTP(w, r)
}

func (g *Gateway) serveHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !strings.EqualFold(r.Host, g.gateOrigin.Host) || r.URL.RawPath != "" || path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	if (isWS || r.Method != "GET" && r.Method != "HEAD") && !g.passOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Header.Get("Service-Worker") != "" || r.URL.Path == "/sw.js" {
		http.NotFound(w, r)
		return
	}
	if r.Method == "CONNECT" || r.Method == "TRACE" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	source := g.clientAddr(r)
	if !source.IsValid() {
		http.Error(w, "invalid source address", 400)
		return
	}
	if r.Method == "GET" && serveLoginAsset(w, r) {
		return
	}
	if r.URL.Path == mount+"/login" && r.Method == "GET" {
		_, active := g.session(r)
		g.loginPage(w, 200, "", active == nil)
		return
	}
	if r.URL.Path == mount+"/password" && r.Method == "POST" {
		if !g.opt.Password {
			http.NotFound(w, r)
			return
		}
		g.password(w, r, source)
		return
	}
	if r.URL.Path == mount+"/oidc" && r.Method == "GET" {
		if g.opt.OIDC == nil {
			http.NotFound(w, r)
			return
		}
		if !g.allow(source, time.Now()) {
			w.Header().Set("Retry-After", "60")
			g.page(w, 429, "尝试次数过多。请稍等一分钟再试。")
			return
		}
		g.opt.OIDC.Begin(w, r)
		return
	}
	if r.URL.Path == mount+"/callback" && r.Method == "GET" {
		if g.opt.OIDC == nil {
			http.NotFound(w, r)
			return
		}
		expected, actor, e := finishBrowserActor(g.opt.OIDC, w, r)
		if e != nil || expected.UID < g.opt.MinUID || !validUser(expected.Name) {
			g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
			return
		}
		v, e := g.opt.Launcher.Call(r.Context(), LaunchRequest{Op: "login", Mode: "oidc", Username: expected.Name, ExpectedUID: expected.UID, ExpectedGID: expected.GID, RemoteAddr: source.String()})
		u, ok := g.replyUser(v)
		if e != nil || !ok || u != expected || !g.createSession(w, u, v.Generation, time.Now(), actor) {
			g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
			return
		}
		g.retireBrowserSession(g.session(r))
		http.Redirect(w, r, g.base.URL("/"), http.StatusSeeOther)
		return
	}
	t, s := g.session(r)
	directBundle := !isWS && (r.Method == http.MethodGet || r.Method == http.MethodHead) && webbase.ManagedBundlePath(r.URL.Path)
	if s != nil && needsBrowserExpectation(r, isWS) {
		var current bool
		r, current = requireBrowserExpectation(r, s.browserExpected)
		if !current {
			http.Error(w, "browser session changed", http.StatusConflict)
			return
		}
	}
	if (r.URL.Path == mount+"/logout" || r.URL.Path == "/api/auth/logout") && r.Method == "POST" {
		g.retireBrowserSession(t, s)
		g.erase(w)
		if r.URL.Path == "/api/auth/logout" {
			w.WriteHeader(204)
			return
		}
		http.Redirect(w, r, g.base.URL(mount+"/login"), http.StatusSeeOther)
		return
	}
	if r.URL.Path == mount || strings.HasPrefix(r.URL.Path, mount+"/") {
		http.NotFound(w, r)
		return
	}
	if s == nil {
		if r.Method == "GET" && !isWS && !directBundle && !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/ws/") {
			http.Redirect(w, r, g.base.URL(mount+"/login"), http.StatusSeeOther)
			return
		}
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/api/auth/status" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"state": "disabled", "multiUser": true, "rpIdValid": false, "hasPasskeyForRpId": false, "passkeyCount": 0, "sessionCount": 1, "recoveryCodesRemaining": 0})
		return
	}
	if r.URL.Path == "/local" || strings.HasPrefix(r.URL.Path, "/local/") || r.URL.Path == "/api/auth" || strings.HasPrefix(r.URL.Path, "/api/auth/") {
		http.NotFound(w, r)
		return
	}
	if !g.opt.Permitted(r) {
		http.NotFound(w, r)
		return
	}
	if directBundle {
		g.serveSignedInBundle(w, r, s)
		return
	}
	g.proxy(w, r, s, source)
}
func (g *Gateway) password(w http.ResponseWriter, r *http.Request, source netip.Addr) {
	if !g.allow(source, time.Now()) {
		w.Header().Set("Retry-After", "60")
		g.page(w, 429, "尝试次数过多。请稍等一分钟再试。")
		return
	}
	select {
	case g.pam <- struct{}{}:
		defer func() { <-g.pam }()
	default:
		g.page(w, 429, "当前登录请求较多，请稍后重试。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.ParseForm() != nil || len(r.PostForm["username"]) != 1 || len(r.PostForm["password"]) != 1 {
		g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
		return
	}
	username, password := r.PostForm.Get("username"), r.PostForm.Get("password")
	if !validUser(username) || len(password) == 0 || len(password) > 1024 {
		g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
		return
	}
	v, e := g.opt.Launcher.Call(r.Context(), LaunchRequest{Op: "login", Mode: "pam", Username: username, Password: password, RemoteAddr: source.String()})
	u, ok := g.replyUser(v)
	if e != nil || !ok || !g.createSession(w, u, v.Generation, time.Now(), verifiedActor{}) {
		g.page(w, 401, "登录失败。请检查输入或确认此账号有访问权限。")
		return
	}
	g.retireBrowserSession(g.session(r))
	http.Redirect(w, r, g.base.URL("/"), http.StatusSeeOther)
}
