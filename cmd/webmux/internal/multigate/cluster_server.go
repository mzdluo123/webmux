//go:build linux || windows

package multigate

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
	"golang.org/x/oauth2"
)

const clusterCookie = "__Host-webmux-cluster"

// ClusterServer exposes browser, tunnel, and combined handlers along with the
// TLS configuration for node connections.
type ClusterServer struct {
	Browser   http.Handler
	Tunnel    http.Handler
	Combined  http.Handler
	TunnelTLS *tls.Config
	fleet     *multiregistry.PrivateFleet
}

// IsOnline reports whether the enrolled node currently has a live outbound WSS control tunnel.
func (s *ClusterServer) IsOnline(id string) bool {
	return s != nil && s.fleet != nil && s.fleet.IsOnline(id)
}

type clusterNode struct {
	platform string
	mode     string
	resource string
	grant    string
	active   atomic.Int32
	samples  []int32
}

type clusterSite struct {
	*clusterState
	login                   *OIDCClient
	base                    webbase.Prefix
	publicOrigin            string
	host, profile, provider string
	mu                      sync.Mutex
	sessions                map[string]*clusterLogin
}

type clusterState struct {
	cfg            ClusterConfig
	fleet          *multiregistry.PrivateFleet
	vault          *clusterVault
	workerHost     string
	trustedProxies []netip.Prefix
	nodes          map[string]*clusterNode
	rules          map[string]map[string]ClusterRule
	catalog        sync.Mutex
	labels         map[string]clusterLabel
}

type clusterLogin struct {
	mu                 sync.Mutex
	actor              verifiedActor
	token              *oauth2.Token
	refreshed, expires time.Time
	allowed            map[string]bool
	admin              bool
	handles            map[string]string
	winUnlocked        map[string]bool
	linuxUnlocked      map[string]bool
}

func newClusterBrowserHandler(sites map[string]*clusterSite) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var selected *clusterSite
		for _, site := range sites {
			if site.host != r.Host {
				continue
			}
			sBase := site.siteBase()
			if sBase != "" && r.URL.Path == string(sBase) {
				http.Redirect(w, r, sBase.URL("/"), http.StatusPermanentRedirect)
				return
			}
			if strings.HasPrefix(r.URL.Path, sBase.URL("/")) && (selected == nil || len(sBase) > len(selected.siteBase())) {
				selected = site
			}
		}
		if selected == nil {
			http.NotFound(w, r)
			return
		}
		selected.ServeHTTP(w, r)
	})
}

func clusterClientAddr(r *http.Request, proxies []netip.Prefix) netip.Addr {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	var peer netip.Addr
	if err == nil {
		peer = parseIP(h)
	}
	if peer.IsValid() && peer.IsLoopback() {
		chain := r.Header.Values("X-Forwarded-For")
		if len(chain) == 1 && len(chain[0]) <= 2048 {
			if len(proxies) == 0 {
				if ip := parseIP(strings.TrimSpace(chain[0])); ip.IsValid() {
					return ip
				}
			} else {
				hops := strings.Split(chain[0], ",")
				if len(hops) <= 16 {
					parsed := make([]netip.Addr, 0, len(hops))
					validChain := true
					for _, raw := range hops {
						p := parseIP(strings.TrimSpace(raw))
						if !p.IsValid() {
							validChain = false
							break
						}
						parsed = append(parsed, p)
					}
					if validChain {
						for i := len(parsed) - 1; i >= 0; i-- {
							if !trusted(parsed[i], proxies) {
								return parsed[i]
							}
						}
					}
				}
			}
		}
	}
	return requestClientAddr(r, proxies)
}

func (c *clusterState) ruleFor(subject, slug string) (ClusterRule, bool) {
	byNode := c.rules[subject]
	if byNode == nil {
		return ClusterRule{}, false
	}
	rule, ok := byNode[slug]
	return rule, ok
}

func (c *clusterState) hasAnyRule(subject string) bool {
	return len(c.rules[subject]) > 0
}

func (c *clusterState) nodeAllowed(subject string, allowed map[string]bool, slug string, n *clusterNode) bool {
	if n == nil {
		return false
	}
	if n.resource != "" && allowed[n.resource] {
		return true
	}
	_, ok := c.ruleFor(subject, slug)
	return ok
}

func (c *clusterState) nodeAdmin(subject string, oidcAdmin bool, allowed map[string]bool, slug string, n *clusterNode) bool {
	if n == nil {
		return false
	}
	if oidcAdmin && c.nodeAllowed(subject, allowed, slug, n) {
		return true
	}
	rule, ok := c.ruleFor(subject, slug)
	return ok && rule.Admin
}

func (c *clusterSite) permissions(ctx context.Context, s *clusterLogin, slug string) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !s.expires.After(now) {
		return false, false
	}
	if c.login != nil && c.cfg.ResourceClaim != "" && now.Sub(s.refreshed) >= 10*time.Second {
		info, err := c.login.provider.UserInfo(oidc.ClientContext(context.WithoutCancel(ctx), c.login.httpClient), oauth2.StaticTokenSource(s.token))
		var fields map[string]any
		if err != nil || info.Subject != s.actor.subject || info.Claims(&fields) != nil || fields["preferred_username"] != s.actor.username {
			s.expires = time.Time{}
			return false, false
		}
		ids, ok := fields[c.cfg.ResourceClaim].([]any)
		if !ok {
			if fields[c.cfg.ResourceClaim] == nil && c.hasAnyRule(s.actor.subject) {
				ids = nil
			} else {
				s.expires = time.Time{}
				return false, false
			}
		}
		s.allowed = make(map[string]bool, len(ids))
		for _, id := range ids {
			if v, isStr := id.(string); isStr && v != "" {
				s.allowed[v] = true
			}
		}
		s.admin = c.cfg.AdminClaim != "" && fields[c.cfg.AdminClaim] == true
		s.refreshed = now
	}
	if slug == "" {
		return true, true
	}
	node := c.nodes[slug]
	if c.login == nil {
		if node == nil {
			return true, false
		}
		if len(c.rules) == 0 {
			return true, true
		}
		_, ok := c.ruleFor("*", slug)
		return true, ok
	}
	return true, c.nodeAllowed(s.actor.subject, s.allowed, slug, node)
}

func (c *clusterSite) finish(w http.ResponseWriter, r *http.Request) {
	var tok *oauth2.Token
	var dest string
	actor, err := c.login.exchangeVerified(w, r, &tok, &dest)
	if err != nil || !validUser(actor.username) || !strings.HasPrefix(dest, c.login.base.URL("/")) || strings.HasPrefix(dest, "//") {
		http.Error(w, "Sign-in failed", http.StatusUnauthorized)
		return
	}
	s := &clusterLogin{actor: actor, token: tok, expires: time.Now().Add(8 * time.Hour), handles: make(map[string]string)}
	if !tok.Expiry.IsZero() && tok.Expiry.Before(s.expires) {
		s.expires = tok.Expiry
	}
	if ok, _ := c.permissions(r.Context(), s, ""); !ok {
		http.Error(w, "Resource claims unavailable", http.StatusForbidden)
		return
	}
	key, err := newOpaque()
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, other := range c.sessions {
		if !other.mu.TryLock() {
			continue
		}
		if !other.expires.After(time.Now()) {
			delete(c.sessions, id)
		}
		other.mu.Unlock()
	}
	if err != nil || len(c.sessions) >= 4096 {
		http.Error(w, "Busy", http.StatusServiceUnavailable)
		return
	}
	c.sessions[key] = s
	http.SetCookie(w, c.login.base.Cookie(clusterCookie, key, int(time.Until(s.expires).Seconds())))
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (c *clusterSite) watch(ctx context.Context, cancel context.CancelFunc, s *clusterLogin, slug string, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if valid, ok := c.permissions(ctx, s, slug); !valid || !ok {
				cancel()
				return
			}
		}
	}
}

func (c *clusterSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	base := c.siteBase()
	rel := strings.TrimPrefix(r.URL.Path, base.URL("/"))
	slug, tail, slash := strings.Cut(rel, "/")
	node := c.nodes[slug]
	ws := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	if r.Host != c.host || r.URL.RawPath != "" || strings.ContainsAny(rel, "\\\r\n") || path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if (ws || r.Method != http.MethodGet && r.Method != http.MethodHead || len(r.Header.Values("Origin")) > 0) && (len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != c.sitePublicOrigin()) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if rel == "callback" && r.Method == http.MethodGet {
		if c.login == nil {
			http.NotFound(w, r)
			return
		}
		c.finish(w, r)
		return
	}
	if node == nil && !isClusterCatalogAsset(rel) && slug != "api" {
		http.NotFound(w, r)
		return
	}
	var s *clusterLogin
	if c.login == nil {
		allowMint := !ws && (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			!isClusterCatalogSubresource(rel) && slug != "api" && !strings.HasPrefix(tail, "api/")
		s = c.resolveNoOIDCSession(w, r, allowMint)
	} else if cookie, err := r.Cookie(base.Cookie(clusterCookie, "", 0).Name); err == nil {
		c.mu.Lock()
		s = c.sessions[cookie.Value]
		c.mu.Unlock()
	}
	checkSlug := ""
	if node != nil {
		checkSlug = slug
	}
	valid, allowed := false, false
	if s != nil {
		valid, allowed = c.permissions(r.Context(), s, checkSlug)
	}
	if !valid {
		if c.login == nil || ws || r.Method != http.MethodGet || slug == "api" || strings.HasPrefix(tail, "api/") || isClusterCatalogSubresource(rel) {
			c.reply(w, http.StatusUnauthorized, nil)
			return
		}
		c.login.Begin(w, r)
		return
	}
	if !allowed {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}
	if node == nil {
		if slug == "api" {
			c.list(w, r, s, tail)
			return
		}
		c.serveCatalogAsset(w, r, rel)
		return
	}
	if !slash {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusPermanentRedirect)
		return
	}
	if r.Method == http.MethodGet && tail == "api/auth/status" {
		if node.platform == "windows" && node.mode == clusterModeMultiUser {
			s.mu.Lock()
			unlocked := s.winUnlocked[slug]
			s.mu.Unlock()
			if !unlocked {
				http.Error(w, `{"error":"windows_credentials_required"}`, http.StatusPreconditionRequired)
				return
			}
		} else if c.isLinuxPAMClusterNode(node) {
			s.mu.Lock()
			unlocked := s.linuxUnlocked[slug]
			s.mu.Unlock()
			if !unlocked {
				http.Error(w, `{"error":"authentication_required"}`, http.StatusUnauthorized)
				return
			}
		}
		serveDisabledAuthStatus(w)
		return
	}
	if r.Method == http.MethodPost && tail == "api/auth/logout" {
		s.mu.Lock()
		s.expires = time.Time{}
		s.mu.Unlock()
		http.SetCookie(w, base.Cookie(clusterCookie, "", -1))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodPost && tail == strings.TrimPrefix(mount, "/")+"/logout" && !c.isLinuxPAMClusterNode(node) {
		s.mu.Lock()
		s.expires = time.Time{}
		s.mu.Unlock()
		http.SetCookie(w, base.Cookie(clusterCookie, "", -1))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	c.serveNodeWorkspace(w, r, s, node, base, slug, tail, ws)
}
