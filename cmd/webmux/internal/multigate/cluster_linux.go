package multigate

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rainchan/webmux/internal/webbase"
	"golang.org/x/oauth2"
)

// ClusterConfig associates external HTTPS mounts with one confidential client.
type ClusterConfig struct {
	Listen                                          string
	Issuer, ClientID, SecretFile, IssuerDialAddress string
	ResourceClaim, AdminClaim                       string
	Certificate, Key, Assets, Labels                string
	Sites                                           []struct{ Origin, BasePath, Profile, Provider string }
	Nodes                                           map[string]struct{ Address, ServerName, CA, Resource string }
}

type clusterNode struct {
	resource string
	proxy    *httputil.ReverseProxy
	active   atomic.Int32
	online   atomic.Bool
	samples  []int32
}
type clusterSite struct {
	*clusterState
	login                   *OIDCClient
	host, profile, provider string
	mu                      sync.Mutex
	sessions                map[string]*clusterLogin
}
type clusterState struct {
	cfg     ClusterConfig
	nodes   map[string]*clusterNode
	catalog sync.Mutex
	labels  map[string]clusterLabel
}
type clusterLogin struct {
	mu                 sync.Mutex
	actor              verifiedActor
	token              *oauth2.Token
	refreshed, expires time.Time
	allowed            map[string]bool
	admin              bool
	handles            map[string]string
}

const clusterCookie = "__Host-webmux-cluster"

// NewCluster serves catalog and node requests behind a trusted local proxy.
func NewCluster(ctx context.Context, c ClusterConfig) (http.Handler, error) {
	secret, e := os.ReadFile(c.SecretFile)
	if e != nil {
		return nil, e
	}
	cert, e := tls.LoadX509KeyPair(c.Certificate, c.Key)
	if e != nil {
		return nil, e
	}
	state := &clusterState{cfg: c, nodes: map[string]*clusterNode{}, labels: map[string]clusterLabel{}}
	if len(c.Sites) == 0 || len(c.Nodes) == 0 || c.ResourceClaim == "" {
		return nil, errors.New("missing cluster settings")
	}
	if b, err := os.ReadFile(c.Labels); err == nil {
		if json.Unmarshal(b, &state.labels) != nil || state.labels == nil {
			return nil, errors.New("invalid server labels")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	valid := regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$")
	for slug, n := range c.Nodes {
		addr, err := netip.ParseAddrPort(n.Address)
		pool := x509.NewCertPool()
		pem, readErr := os.ReadFile(n.CA)
		if err != nil || addr.Port() == 0 || readErr != nil || !pool.AppendCertsFromPEM(pem) || !valid.MatchString(slug) || slug == "api" || slug == "callback" || n.Resource == "" || n.ServerName == "" {
			return nil, errors.New("invalid cluster node: " + slug)
		}
		cfg := &tls.Config{RootCAs: pool, ServerName: n.ServerName, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		node := &clusterNode{resource: n.Resource, samples: []int32{}}
		node.proxy = newClusterProxy(n.Address, cfg)
		state.nodes[slug] = node
		go state.sample(ctx, node, cfg, n.Address)
	}
	sites := map[string]*clusterSite{}

	for _, site := range c.Sites {
		o := OIDCOptions{Issuer: c.Issuer, ClientID: c.ClientID, ClientSecret: strings.TrimSpace(string(secret)), PublicOrigin: site.Origin, BasePath: site.BasePath, UsernameClaim: "preferred_username", IssuerDialAddress: c.IssuerDialAddress, SameNameNSS: true}
		if e = validateOIDCOptions(o); e != nil {
			return nil, e
		}
		base, _ := webbase.Parse(site.BasePath)
		host := strings.TrimPrefix(site.Origin, "https://")
		key := host + base.URL("/")
		if sites[key] != nil {
			return nil, errors.New("duplicate cluster site")
		}

		login, err := newOIDCClient(ctx, o, base, base.URL("/callback"), "__Host-webmux-cluster-flow")
		if err != nil {
			return nil, err
		}

		if !secureURL(login.provider.UserInfoEndpoint()) {
			return nil, errors.New("missing HTTPS UserInfo endpoint")
		}
		sites[key] = &clusterSite{clusterState: state, login: login, host: host, profile: site.Profile, provider: site.Provider, sessions: map[string]*clusterLogin{}}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var selected *clusterSite
		for _, site := range sites {
			if site.host == r.Host && strings.HasPrefix(r.URL.Path, site.login.base.URL("/")) && (selected == nil || len(site.login.base) > len(selected.login.base)) {
				selected = site
			}
		}
		if selected == nil {
			http.NotFound(w, r)
			return
		}
		selected.ServeHTTP(w, r)
	}), nil
}

func (c *clusterSite) permissions(ctx context.Context, s *clusterLogin, resource string) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !s.expires.After(now) {
		return false, false
	}
	if now.Sub(s.refreshed) >= 10*time.Second {
		info, err := c.login.provider.UserInfo(oidc.ClientContext(context.WithoutCancel(ctx), c.login.httpClient), oauth2.StaticTokenSource(s.token))
		var fields map[string]any
		if err != nil || info.Subject != s.actor.subject || info.Claims(&fields) != nil || fields["preferred_username"] != s.actor.username {
			s.expires = time.Time{}
			return false, false
		}
		ids, ok := fields[c.cfg.ResourceClaim].([]any)
		if !ok {
			s.expires = time.Time{}
			return false, false
		}
		s.allowed = map[string]bool{}
		for _, id := range ids {
			if v, ok := id.(string); ok && v != "" {
				s.allowed[v] = true
			}
		}
		s.admin = c.cfg.AdminClaim != "" && fields[c.cfg.AdminClaim] == true
		s.refreshed = now
	}
	return true, resource == "" || s.allowed[resource]
}

func (c *clusterSite) finish(w http.ResponseWriter, r *http.Request) {
	var tok *oauth2.Token
	var dest string
	actor, err := c.login.exchangeVerified(w, r, &tok, &dest)
	if err != nil || !validUser(actor.username) || !strings.HasPrefix(dest, c.login.base.URL("/")) || strings.HasPrefix(dest, "//") {
		http.Error(w, "Sign-in failed", http.StatusUnauthorized)
		return
	}
	s := &clusterLogin{actor: actor, token: tok, expires: time.Now().Add(8 * time.Hour), handles: map[string]string{}}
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

func (c *clusterSite) watch(ctx context.Context, cancel context.CancelFunc, s *clusterLogin, resource string, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, ok := c.permissions(ctx, s, resource); !ok {
				cancel()
				return
			}
		}
	}
}

func (c *clusterSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	base := c.login.base
	rel := strings.TrimPrefix(r.URL.Path, base.URL("/"))
	slug, tail, slash := strings.Cut(rel, "/")
	node := c.nodes[slug]
	ws := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	if r.Host != c.host || r.URL.RawPath != "" || strings.ContainsAny(rel, "\\\r\n") || path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if (ws || r.Method != "GET" && r.Method != "HEAD") && (len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != c.login.opts.PublicOrigin) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if rel == "callback" && r.Method == "GET" {
		c.finish(w, r)
		return
	}
	if node == nil && rel != "" && rel != "index.html" && slug != "api" {
		http.NotFound(w, r)
		return
	}
	var s *clusterLogin
	cookie, err := r.Cookie(base.Cookie(clusterCookie, "", 0).Name)
	if err == nil {
		c.mu.Lock()
		s = c.sessions[cookie.Value]
		c.mu.Unlock()
	}
	var resource string
	if node != nil {
		resource = node.resource
	}
	valid, allowed := false, false
	if s != nil {
		valid, allowed = c.permissions(r.Context(), s, resource)
	}
	if !valid {
		if ws || r.Method != "GET" || slug == "api" || strings.HasPrefix(tail, "api/") {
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
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		http.ServeFile(w, r, filepath.Join(c.cfg.Assets, "index.html"))
		return
	}
	if !slash {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusPermanentRedirect)
		return
	}
	if r.Method == "POST" && (tail == "api/auth/logout" || tail == strings.TrimPrefix(mount, "/")+"/logout") {
		s.mu.Lock()
		s.expires = time.Time{}
		s.mu.Unlock()
		http.SetCookie(w, base.Cookie(clusterCookie, "", -1))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mu.Lock()
	handle := s.handles[slug]
	if handle == "" {
		handle, err = newOpaque()
		s.handles[slug] = handle
	}
	s.mu.Unlock()
	if err != nil {
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	identity, _ := json.Marshal(clusterIdentity{handle, s.actor.subject, s.actor.username})
	r.Header.Set(identityHeader, base64.RawURLEncoding.EncodeToString(identity))
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go c.watch(ctx, cancel, s, resource, 10*time.Second)
	node.active.Add(1)
	defer node.active.Add(-1)
	node.proxy.ServeHTTP(w, r.WithContext(ctx))
}

func newClusterProxy(address string, cfg *tls.Config) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{Transport: &http.Transport{TLSClientConfig: cfg, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 5 * time.Second, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext},
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = "https"
			p.Out.URL.Host = address
			h := p.Out.Header
			h.Del("Cookie")
			h.Del("Authorization")
			h.Del(webbase.WorkerHeader)
			h.Set(identityHeader, p.In.Header.Get(identityHeader))
			h.Set("X-Forwarded-For", p.In.Header.Get("X-Forwarded-For"))
			h.Set("X-Forwarded-Proto", "https")
		}, ModifyResponse: func(resp *http.Response) error { resp.Header.Del("Set-Cookie"); return nil }}
}
