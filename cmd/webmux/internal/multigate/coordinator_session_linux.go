//go:build linux

package multigate

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

const coordinatorMount = "/__webmux/coordinator"
const coordinatorCookie = "__Host-webmux-fleet-session"
const coordinatorFlowCookie = "__Host-webmux-fleet-oidc"
const coordinatorTTL = 8 * time.Hour

// CoordinatorOptions intentionally has no password interface, Launcher, UID,
// NSS, worker path or machine credential. Configuring a verifier is mandatory.
type CoordinatorOptions struct {
	Issuer, ClientID, ClientSecret, Origin, BasePath string
	TrustedProxies                                   []netip.Prefix
}
type coordinatorSession struct {
	actor    verifiedActor
	sourceIP netip.Addr
	lifetime context.Context
	cancel   context.CancelFunc
	expires  time.Time
}
type CoordinatorSessions struct {
	origin         *url.URL
	base           webbase.Prefix
	oidc           *OIDCClient
	trustedProxies []netip.Prefix
	service        context.Context
	mu             sync.Mutex
	sessions       map[string]coordinatorSession
}

// NewCoordinatorSessions accepts only a configured HTTPS OIDC verifier. This
// is a private composition object, not installed by the stock gateway/CLI.
func NewCoordinatorSessions(service context.Context, cfg CoordinatorOptions) (*CoordinatorSessions, error) {
	options := OIDCOptions{Issuer: cfg.Issuer, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, PublicOrigin: cfg.Origin, BasePath: cfg.BasePath, UsernameClaim: "preferred_username"}
	if service == nil || service.Err() != nil {
		return nil, errors.New("coordinator requires service lifecycle")
	}
	if err := validateOIDCOptions(options); err != nil {
		return nil, err
	}
	for _, p := range cfg.TrustedProxies {
		if !p.IsValid() || p.Bits() == 0 || p.Addr().Is4In6() {
			return nil, errors.New("invalid coordinator trusted proxy network")
		}
	}
	base, _ := webbase.Parse(cfg.BasePath)
	origin, _ := url.Parse(cfg.Origin)
	verifier, err := newOIDCClient(service, options, base, base.URL(coordinatorMount+"/callback"), coordinatorFlowCookie)
	if err != nil {
		return nil, err
	}
	c := newCoordinatorSessions(service, origin, base, verifier)
	c.trustedProxies = append([]netip.Prefix(nil), cfg.TrustedProxies...)
	return c, nil
}
func newCoordinatorSessions(service context.Context, origin *url.URL, base webbase.Prefix, verifier *OIDCClient) *CoordinatorSessions {
	return &CoordinatorSessions{origin: origin, base: base, oidc: verifier, service: service, sessions: make(map[string]coordinatorSession)}
}

// AuthHandler registers only the OIDC lifecycle itself. The caller mounts the
// normalized prefix once and owns the login UI and existing-terminal routes.
func (c *CoordinatorSessions) AuthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if c == nil || c.oidc == nil || c.service.Err() != nil || r.Host != c.origin.Host || r.URL.RawPath != "" {
		http.NotFound(w, r)
		return
	}
	switch {
	case r.URL.Path == coordinatorMount+"/oidc" && r.Method == http.MethodPost && c.sameOrigin(r):
		source := requestClientAddr(r, c.trustedProxies)
		if !multiregistry.ValidSourceIP(source) {
			http.Error(w, "Valid client address required.", http.StatusBadRequest)
			return
		}
		if _, s := c.session(r); s.lifetime != nil && s.sourceIP == source {
			http.Redirect(w, r, c.base.URL("/"), http.StatusSeeOther)
			return
		}
		c.oidc.Begin(w, r)
	case r.URL.Path == coordinatorMount+"/callback" && r.Method == http.MethodGet:
		source := requestClientAddr(r, c.trustedProxies)
		if !multiregistry.ValidSourceIP(source) {
			http.Error(w, "Valid client address required.", http.StatusBadRequest)
			return
		}
		if _, s := c.session(r); s.lifetime != nil && s.sourceIP == source {
			http.Redirect(w, r, c.base.URL("/"), http.StatusSeeOther)
			return
		}
		actor, err := c.oidc.finishVerified(w, r)
		if err != nil {
			http.Error(w, "Unified sign-in was not accepted.", http.StatusUnauthorized)
			return
		}
		if err = c.create(w, actor, source); err != nil {
			http.Error(w, "Sign-in unavailable.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, c.base.URL("/"), http.StatusSeeOther)
	case r.URL.Path == coordinatorMount+"/logout" && r.Method == http.MethodPost && c.sameOrigin(r):
		id, s := c.session(r)
		if s.cancel != nil {
			c.mu.Lock()
			delete(c.sessions, id)
			c.mu.Unlock()
			s.cancel()
		}
		http.SetCookie(w, c.base.Cookie(coordinatorCookie, "", -1))
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}
func (c *CoordinatorSessions) sameOrigin(r *http.Request) bool {
	v := r.Header.Values("Origin")
	if len(v) != 1 || v[0] != c.origin.String() {
		return false
	}
	site := r.Header.Values("Sec-Fetch-Site")
	return len(site) == 0 || (len(site) == 1 && site[0] == "same-origin")
}
func (c *CoordinatorSessions) create(w http.ResponseWriter, actor verifiedActor, source netip.Addr) error {
	if actor.issuer == "" || actor.subject == "" || !multiregistry.ValidSourceIP(source) || c.service.Err() != nil {
		return errors.New("missing verified actor")
	}
	id, err := newOpaque()
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, s := range c.sessions {
		if !s.expires.After(now) || s.lifetime.Err() != nil {
			delete(c.sessions, k)
			s.cancel()
		}
	}
	if len(c.sessions) >= maxSessions {
		return errors.New("coordinator sessions full")
	}
	expires := now.Add(coordinatorTTL)
	lifetime, cancel := context.WithDeadline(c.service, expires)
	c.sessions[id] = coordinatorSession{actor: actor, sourceIP: source, lifetime: lifetime, cancel: cancel, expires: expires}
	http.SetCookie(w, c.base.Cookie(coordinatorCookie, id, int(coordinatorTTL/time.Second)))
	return nil
}
func (c *CoordinatorSessions) session(r *http.Request) (string, coordinatorSession) {
	if r.Host != c.origin.Host || c.service.Err() != nil {
		return "", coordinatorSession{}
	}
	cookie, err := r.Cookie(c.base.Cookie(coordinatorCookie, "", 0).Name)
	if err != nil || len(cookie.Value) != 43 {
		return "", coordinatorSession{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.sessions[cookie.Value]
	if !ok {
		return "", coordinatorSession{}
	}
	if !s.expires.After(time.Now()) || s.lifetime.Err() != nil {
		delete(c.sessions, cookie.Value)
		s.cancel()
		return "", coordinatorSession{}
	}
	return cookie.Value, s
}

// CoordinatorBindingPolicy must find a server-owned existing target binding
// for the verified issuer/subject. Display names and claims cannot select an
// OS user. The target broker reauthorizes separately on every data handoff.
type CoordinatorBindingPolicy func(context.Context, string, string, multiregistry.AttachmentRequest) (multiregistry.TerminalBinding, error)

func (c *CoordinatorSessions) Attach(r *http.Request, fleet *multiregistry.PrivateFleet, selected multiregistry.AttachmentRequest, policy CoordinatorBindingPolicy) (*multiregistry.DataConn, error) {
	if c == nil || !c.sameOrigin(r) || fleet == nil || policy == nil {
		return nil, multiregistry.ErrAttachment
	}
	id, s := c.session(r)
	// A changed endpoint must establish a new verified login session; never
	// silently replace the immutable address on an existing cookie.
	if s.lifetime == nil || !multiregistry.ValidSourceIP(s.sourceIP) ||
		requestClientAddr(r, c.trustedProxies) != s.sourceIP {
		return nil, multiregistry.ErrAttachment
	}
	return fleet.AttachExisting(r.Context(), selected, func(ctx context.Context, req multiregistry.AttachmentRequest) (multiregistry.ExistingAccess, error) {
		binding, err := policy(ctx, s.actor.issuer, s.actor.subject, req)
		if err != nil || s.lifetime.Err() != nil {
			return multiregistry.ExistingAccess{}, multiregistry.ErrAttachment
		}
		return multiregistry.ExistingAccess{Session: id, Lifetime: s.lifetime, Binding: binding, SourceIP: s.sourceIP}, nil
	})
}
