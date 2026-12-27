package multigate

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/netip"
	"time"
)

// A mutually authenticated coordinator assigns an independent handle per node and login.
type clusterIdentity struct{ Handle, Subject, Username string }

const identityHeader = "X-Webmux-Identity"

func (g *Gateway) clusterSession(r *http.Request, source netip.Addr) *clientSession {
	if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.Header.Values(identityHeader)) != 1 {
		return nil
	}
	raw, e := base64.RawURLEncoding.DecodeString(r.Header.Get(identityHeader))
	r.Header.Del(identityHeader)
	var id clusterIdentity
	if e != nil || json.Unmarshal(raw, &id) != nil || len(id.Handle) != 43 || id.Subject == "" || !validUser(id.Username) {
		return nil
	}
	key := "cluster:" + id.Handle + ":" + id.Subject + ":" + id.Username
	g.mu.Lock()
	s := g.sessions[key]
	g.mu.Unlock()
	if s != nil {
		if s.endpoint != g || s.ctx.Err() != nil {
			return nil
		}
		return s
	}
	u, e := g.opt.ClusterResolver.ResolveVerified(r.Context(), g.opt.ClusterIssuer, id.Subject, id.Username)
	if e != nil || u.UID < g.opt.MinUID || !validUser(u.Name) {
		return nil
	}
	v, e := g.opt.Launcher.Call(r.Context(), LaunchRequest{Op: "login", Mode: "oidc", Username: u.Name, ExpectedUID: u.UID, ExpectedGID: u.GID, RemoteAddr: source.String()})
	got, ok := g.replyUser(v)
	if e != nil || !ok || got != u || !g.storeSession(key, u, v.Generation, time.Now()) {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sessions[key]
}
