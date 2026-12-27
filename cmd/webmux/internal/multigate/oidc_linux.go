//go:build linux

package multigate

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rainchan/webmux/internal/webbase"
	"golang.org/x/oauth2"
)

const oidcCookie = "__Host-webmux-oidc"

type SubjectResolver interface {
	// ResolveVerified receives verified credentials only. It must reject conflicting
	// mappings and return the intended canonical Linux account. It does not grant root.
	ResolveVerified(context.Context, string, string, string) (User, error)
}
type OIDCOptions struct {
	SameNameNSS                                                 bool
	IssuerDialAddress                                           string
	Issuer, ClientID, ClientSecret, PublicOrigin, UsernameClaim string
	BasePath                                                    string
	Resolver                                                    SubjectResolver
}
type pendingLogin struct {
	expires                               time.Time
	browser, nonce, verifier, destination string
}
type OIDCClient struct {
	cfg        oauth2.Config
	verify     *oidc.IDTokenVerifier
	provider   *oidc.Provider
	opts       OIDCOptions
	httpClient *http.Client
	flowCookie string
	base       webbase.Prefix
	mu         sync.Mutex
	pending    map[string]pendingLogin
}

func secureURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == ""
}
func validateOIDCOptions(o OIDCOptions) error {
	if !secureURL(o.Issuer) || !secureURL(o.PublicOrigin) || o.ClientID == "" || o.ClientSecret == "" ||
		(o.UsernameClaim != "preferred_username" && o.UsernameClaim != "dsm_username") {
		return errors.New("invalid OIDC configuration")
	}
	if o.IssuerDialAddress != "" {
		addr, err := netip.ParseAddrPort(o.IssuerDialAddress)
		if err != nil || addr.Port() == 0 || addr.Addr().IsUnspecified() {
			return errors.New("invalid issuer dial address")
		}
	}
	u, _ := url.Parse(o.PublicOrigin)
	if u.Path != "" || u.ForceQuery || u.RawQuery != "" {
		return errors.New("invalid origin")
	}
	_, err := webbase.Parse(o.BasePath)
	return err
}

func NewOIDC(ctx context.Context, o OIDCOptions) (*OIDCClient, error) {
	if o.Resolver == nil {
		return nil, errors.New("invalid OIDC configuration")
	}
	if err := validateOIDCOptions(o); err != nil {
		return nil, err
	}
	base, _ := webbase.Parse(o.BasePath)
	return newOIDCClient(ctx, o, base, base.URL(mount+"/callback"), oidcCookie)
}
func newOIDCClient(ctx context.Context, o OIDCOptions, base webbase.Prefix, callback, cookie string) (*OIDCClient, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Do not route token requests through ambient environment proxies.
	transport.Proxy = nil
	if o.IssuerDialAddress != "" {
		issuer, _ := url.Parse(o.Issuer)
		port := issuer.Port()
		if port == "" {
			port = "443"
		}
		target := net.JoinHostPort(issuer.Hostname(), port)
		dial := transport.DialContext
		// Override only the TCP destination. TLS and OIDC retain the public issuer.
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if strings.EqualFold(address, target) {
				fast, cancel := context.WithTimeout(ctx, time.Second)
				conn, err := dial(fast, network, o.IssuerDialAddress)
				cancel()
				if err == nil {
					return conn, nil
				}
			}
			return dial(ctx, network, address)
		}
	}
	client := &http.Client{Timeout: 8 * time.Second, Transport: transport, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	ctx = oidc.ClientContext(ctx, client)
	p, err := oidc.NewProvider(ctx, o.Issuer)
	if err != nil {
		transport.CloseIdleConnections()
		return nil, err
	}
	ep := p.Endpoint()
	var metadata struct {
		JWKSURI string `json:"jwks_uri"`
	}
	if p.Claims(&metadata) != nil || !secureURL(metadata.JWKSURI) || !secureURL(ep.AuthURL) || !secureURL(ep.TokenURL) {
		transport.CloseIdleConnections()
		return nil, errors.New("invalid OIDC HTTPS endpoint")
	}
	sc := []string{oidc.ScopeOpenID, "profile"}
	return &OIDCClient{cfg: oauth2.Config{ClientID: o.ClientID, ClientSecret: o.ClientSecret, Endpoint: ep, Scopes: sc, RedirectURL: o.PublicOrigin + callback},
		provider: p, flowCookie: cookie, verify: p.Verifier(&oidc.Config{ClientID: o.ClientID}), opts: o, httpClient: client, base: base, pending: make(map[string]pendingLogin)}, nil
}
func newOpaque() (string, error) {
	var bytes [32]byte
	if _, e := rand.Read(bytes[:]); e != nil {
		return "", e
	}
	return base64.RawURLEncoding.EncodeToString(bytes[:]), nil
}
func (o *OIDCClient) cookie() string {
	if o.flowCookie != "" {
		return o.flowCookie
	}
	return oidcCookie
}

func (o *OIDCClient) Begin(w http.ResponseWriter, r *http.Request) {
	state, e := newOpaque()
	if e != nil {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	browser, e := newOpaque()
	if e != nil {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	nonce, e := newOpaque()
	if e != nil {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	verifier, e := newOpaque()
	if e != nil {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	now := time.Now()
	o.mu.Lock()
	for k, v := range o.pending {
		if !v.expires.After(now) {
			delete(o.pending, k)
		}
	}
	if len(o.pending) >= 1024 {
		o.mu.Unlock()
		http.Error(w, "try again later", http.StatusTooManyRequests)
		return
	}
	o.pending[state] = pendingLogin{now.Add(5 * time.Minute), browser, nonce, verifier, r.URL.RequestURI()}
	o.mu.Unlock()
	http.SetCookie(w, o.base.Cookie(o.cookie(), browser, 300))
	http.Redirect(w, r, o.cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)), http.StatusSeeOther)
}

type verifiedActor struct{ issuer, subject, username string }

func (o *OIDCClient) Finish(w http.ResponseWriter, r *http.Request) (User, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	actor, err := o.finishVerified(w, r.WithContext(ctx))
	if err != nil {
		return User{}, err
	}
	if o.opts.Resolver == nil || !validUser(actor.username) {
		return User{}, errors.New("OIDC login denied")
	}
	return o.opts.Resolver.ResolveVerified(ctx, actor.issuer, actor.subject, actor.username)
}

func (o *OIDCClient) finishVerified(w http.ResponseWriter, r *http.Request) (verifiedActor, error) {
	return o.exchangeVerified(w, r, nil, nil)
}
func (o *OIDCClient) exchangeVerified(w http.ResponseWriter, r *http.Request, access **oauth2.Token, destination *string) (verifiedActor, error) {
	var zero verifiedActor
	denied := errors.New("OIDC login denied")
	query := r.URL.Query()
	codes, states := query["code"], query["state"]
	cookie, e := r.Cookie(o.base.Cookie(o.cookie(), "", 0).Name)
	if e != nil || len(codes) != 1 || len(states) != 1 || len(codes[0]) == 0 || len(codes[0]) > 8192 || len(states[0]) != 43 || len(cookie.Value) != 43 {
		return zero, denied
	}
	state := states[0]
	o.mu.Lock()
	txn, ok := o.pending[state]
	if ok && subtle.ConstantTimeCompare([]byte(txn.browser), []byte(cookie.Value)) == 1 {
		delete(o.pending, state)
	} else {
		ok = false
	}
	o.mu.Unlock()
	if !ok || !txn.expires.After(time.Now()) {
		return zero, denied
	}
	http.SetCookie(w, o.base.Cookie(o.cookie(), "", -1))
	ctx, cancel := context.WithTimeout(oidc.ClientContext(r.Context(), o.httpClient), 10*time.Second)
	defer cancel()
	tok, e := o.cfg.Exchange(ctx, codes[0], oauth2.VerifierOption(txn.verifier))
	if e != nil {
		return zero, denied
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || len(raw) == 0 || len(raw) > 32768 {
		return zero, denied
	}
	id, e := o.verify.Verify(ctx, raw)
	if e != nil || id.Issuer != o.opts.Issuer || id.Subject == "" || len(id.Subject) > 255 ||
		subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(txn.nonce)) != 1 {
		return zero, denied
	}
	var c map[string]any
	if id.Claims(&c) != nil {
		return zero, denied
	}
	// Multiple audiences require an explicit confirmation of this authorized party.
	if z, has := c["azp"]; has {
		v, isString := z.(string)
		if !isString || v != o.opts.ClientID {
			return zero, denied
		}
	} else if len(id.Audience) > 1 {
		return zero, denied
	}
	claim, _ := c[o.opts.UsernameClaim].(string)
	if _, present := c[o.opts.UsernameClaim]; !present && o.opts.SameNameNSS && o.provider != nil {
		endpoint, err := url.Parse(o.provider.UserInfoEndpoint())
		issuer, parseErr := url.Parse(id.Issuer)
		if err != nil || parseErr != nil || !secureURL(endpoint.String()) || endpoint.Host != issuer.Host {
			return zero, denied
		}
		info, err := o.provider.UserInfo(ctx, oauth2.StaticTokenSource(tok))
		var profile map[string]any
		if err != nil || info.Subject != id.Subject || info.Claims(&profile) != nil {
			return zero, denied
		}
		claim, _ = profile[o.opts.UsernameClaim].(string)
	}
	if strings.TrimSpace(id.Subject) != id.Subject {
		return zero, denied
	}
	if access != nil {
		*access = tok
		*destination = txn.destination
	}
	return verifiedActor{id.Issuer, id.Subject, claim}, nil
}
