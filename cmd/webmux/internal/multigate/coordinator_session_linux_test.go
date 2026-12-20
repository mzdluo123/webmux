//go:build linux

package multigate

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
	"golang.org/x/oauth2"
)

func TestCoordinatorVerifiedOIDCSessionWithoutLocalLauncher(t *testing.T) {
	service, stop := context.WithCancel(context.Background())
	defer stop()
	cfg := CoordinatorOptions{Origin: "https://coordinator.example"}
	if _, err := NewCoordinatorSessions(service, cfg); err == nil {
		t.Fatal("started without configured authenticator")
	}
	origin, _ := url.Parse(cfg.Origin)
	base, _ := webbase.Parse("/lab/remote")
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var nonce, expectedChallenge string
	callbackURL := cfg.Origin + base.URL(coordinatorMount+"/callback")
	issuer := "https://fixture-issuer.example"
	tokenSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "form", 400)
			return
		}
		hash := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "fixture-authorization" || base64.RawURLEncoding.EncodeToString(hash[:]) != expectedChallenge || r.Form.Get("redirect_uri") != callbackURL {
			http.Error(w, "exchange contract", 400)
			return
		}
		claims := map[string]any{"iss": issuer, "sub": "directory-stable-subject", "aud": "coordinator-client", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "nonce": nonce}
		body, _ := json.Marshal(claims)
		plain := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(body)
		digest := sha256.Sum256([]byte(plain))
		signature, e := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, digest[:])
		if e != nil {
			http.Error(w, "signature", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "fixture", "token_type": "Bearer", "id_token": plain + "." + base64.RawURLEncoding.EncodeToString(signature)})
	}))
	defer tokenSrv.Close()
	verifier := &OIDCClient{cfg: oauth2.Config{ClientID: "coordinator-client", ClientSecret: "fixture-secret", RedirectURL: callbackURL,
		Endpoint: oauth2.Endpoint{AuthURL: issuer + "/authorize", TokenURL: tokenSrv.URL, AuthStyle: oauth2.AuthStyleInHeader}, Scopes: []string{"openid"}},
		verify: oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&private.PublicKey}}, &oidc.Config{ClientID: "coordinator-client"}),
		opts:   OIDCOptions{Issuer: issuer, ClientID: "coordinator-client"}, httpClient: tokenSrv.Client(), pending: make(map[string]pendingLogin), base: base, flowCookie: coordinatorFlowCookie}
	gateway := newCoordinatorSessions(service, origin, base, verifier)
	gateway.trustedProxies = []netip.Prefix{netip.MustParsePrefix("10.2.0.0/24")}
	source := netip.MustParseAddr("2001:db8::51")
	forward := func(req *http.Request) {
		req.RemoteAddr = "10.2.0.10:443"
		req.Header.Set("X-Forwarded-For", "203.0.113.66, 2001:db8::51, 10.2.0.8")
	}
	handler := base.Handler(http.HandlerFunc(gateway.AuthHandler))
	send := func(method, route, from string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, base.URL(coordinatorMount+route), nil)
		req.Host = origin.Host
		forward(req)
		if from != "" {
			req.Header.Set("Origin", from)
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if w := send("POST", "/oidc", "https://unauthorized.example"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := send("POST", "/password", cfg.Origin); w.Code != 404 {
		t.Fatal("unexpected password route", w.Code)
	}
	begin := send("POST", "/oidc", cfg.Origin)
	if begin.Code != 303 {
		t.Fatal(begin.Code)
	}
	u, e := url.Parse(begin.Header().Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	nonce, expectedChallenge = q.Get("nonce"), q.Get("code_challenge")
	if nonce == "" || expectedChallenge == "" || q.Get("code_challenge_method") != "S256" {
		t.Fatal("OIDC nonce/PKCE missing")
	}
	var stateCookie *http.Cookie
	for _, c := range begin.Result().Cookies() {
		if c.MaxAge > 0 {
			stateCookie = c
		}
	}
	if stateCookie == nil || !stateCookie.Secure || !stateCookie.HttpOnly {
		t.Fatal("state cookie missing")
	}
	cb := "/callback?code=fixture-authorization&state=" + url.QueryEscape(q.Get("state"))
	if w := send("GET", cb, ""); w.Code != 401 {
		t.Fatal("callback accepted without browser state", w.Code)
	}
	callback := send("GET", cb, "", stateCookie)
	if callback.Code != 303 || callback.Header().Get("Location") != base.URL("/") {
		t.Fatal(callback.Code, callback.Body.String())
	}
	if w := send("GET", cb, "", stateCookie); w.Code != 401 {
		t.Fatal("callback replay accepted", w.Code)
	}
	var sessionCookie *http.Cookie
	for _, c := range callback.Result().Cookies() {
		if c.MaxAge > 0 {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.Secure || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || !strings.HasPrefix(sessionCookie.Path, "/lab/remote") {
		t.Fatal("coordinator session cookie missing or unsafe")
	}
	req := httptest.NewRequest("GET", cfg.Origin+"/fixture", nil)
	forward(req)
	req.Header.Set("Origin", cfg.Origin)
	req.AddCookie(sessionCookie)
	_, session := gateway.session(req)
	if session.lifetime == nil || session.actor.issuer != issuer || session.actor.subject != "directory-stable-subject" || session.actor.username != "" || session.sourceIP != source {
		t.Fatal("verified actor incorrectly coupled to local account")
	}
	digest := sha256.Sum256([]byte("synthetic enrolled digest"))
	fleet, e := multiregistry.NewPrivateFleet("/lab/remote", []multiregistry.Enrollment{{Worker: multiregistry.Worker{ID: "alpha", Label: "Lab A"}, ControlDigest: digest}})
	if e != nil {
		t.Fatal(e)
	}
	selected := multiregistry.AttachmentRequest{Node: "alpha", Terminal: "terminal-one"}
	policyCalls := 0
	policy := func(_ context.Context, i, s string, desired multiregistry.AttachmentRequest) (multiregistry.TerminalBinding, error) {
		policyCalls++
		if i != issuer || s != "directory-stable-subject" || desired != selected {
			t.Fatal("mapping received unverified input")
		}
		return multiregistry.TerminalBinding{}, multiregistry.ErrAttachment
	}
	// Even a valid session cookie cannot swap source addresses via a direct
	// spoofed forwarding header or an authenticated proxy's changed peer.
	forged := req.Clone(req.Context())
	forged.RemoteAddr = "192.0.2.77:51000"
	if _, e = gateway.Attach(forged, fleet, selected, policy); e == nil || policyCalls != 0 {
		t.Fatal("direct spoof acquired binding")
	}
	changed := req.Clone(req.Context())
	changed.Header.Set("X-Forwarded-For", "192.0.2.98, 10.2.0.8")
	if _, e = gateway.Attach(changed, fleet, selected, policy); e == nil || policyCalls != 0 {
		t.Fatal("changed address acquired binding")
	}
	if _, e = gateway.Attach(req, fleet, selected, policy); e == nil || policyCalls != 1 {
		t.Fatal("explicit denied mapping not honored")
	}
	if w := send("POST", "/logout", cfg.Origin, sessionCookie); w.Code != 204 {
		t.Fatal(w.Code)
	}
	select {
	case <-session.lifetime.Done():
	default:
		t.Fatal("logout did not cancel session")
	}
	if _, e = gateway.Attach(req, fleet, selected, policy); e == nil || policyCalls != 1 {
		t.Fatal("expired session resolved a binding")
	}
}
