package api_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/internal/auth"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
)

func testCBORHead(major byte, n uint64) []byte {
	prefix := major << 5
	switch {
	case n < 24:
		return []byte{prefix | byte(n)}
	case n <= 0xff:
		return []byte{prefix | 24, byte(n)}
	default:
		out := make([]byte, 3)
		out[0] = prefix | 25
		binary.BigEndian.PutUint16(out[1:], uint16(n))
		return out
	}
}

func testCBORInt(v int64) []byte {
	if v >= 0 {
		return testCBORHead(0, uint64(v))
	}
	return testCBORHead(1, uint64(-1-v))
}

func testCBORBytes(b []byte) []byte { return append(testCBORHead(2, uint64(len(b))), b...) }
func testCBORText(s string) []byte  { return append(testCBORHead(3, uint64(len(s))), []byte(s)...) }

type apiTestKey struct {
	credID []byte
	priv   *ecdsa.PrivateKey
	cose   []byte
}

func newAPITestKey(t *testing.T) apiTestKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x, y := make([]byte, 32), make([]byte, 32)
	priv.X.FillBytes(x)
	priv.Y.FillBytes(y)
	var cose []byte
	cose = append(cose, testCBORHead(5, 5)...)
	cose = append(cose, testCBORInt(1)...)
	cose = append(cose, testCBORInt(2)...)
	cose = append(cose, testCBORInt(3)...)
	cose = append(cose, testCBORInt(auth.AlgES256)...)
	cose = append(cose, testCBORInt(-1)...)
	cose = append(cose, testCBORInt(1)...)
	cose = append(cose, testCBORInt(-2)...)
	cose = append(cose, testCBORBytes(x)...)
	cose = append(cose, testCBORInt(-3)...)
	cose = append(cose, testCBORBytes(y)...)
	credID := make([]byte, 16)
	_, _ = rand.Read(credID)
	return apiTestKey{credID: credID, priv: priv, cose: cose}
}

func (k apiTestKey) attest(rpID, origin, challenge string) (string, string) {
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": challenge, "origin": origin})
	rpHash := sha256.Sum256([]byte(rpID))
	var ad []byte
	ad = append(ad, rpHash[:]...)
	ad = append(ad, 0x45) // UP | UV | AT
	ad = append(ad, 0, 0, 0, 0)
	ad = append(ad, make([]byte, 16)...)
	var lb [2]byte
	binary.BigEndian.PutUint16(lb[:], uint16(len(k.credID)))
	ad = append(ad, lb[:]...)
	ad = append(ad, k.credID...)
	ad = append(ad, k.cose...)
	var att []byte
	att = append(att, testCBORHead(5, 3)...)
	att = append(att, testCBORText("fmt")...)
	att = append(att, testCBORText("none")...)
	att = append(att, testCBORText("attStmt")...)
	att = append(att, testCBORHead(5, 0)...)
	att = append(att, testCBORText("authData")...)
	att = append(att, testCBORBytes(ad)...)
	return base64.RawURLEncoding.EncodeToString(cd), base64.RawURLEncoding.EncodeToString(att)
}

func (k apiTestKey) assert(t *testing.T, rpID, origin, challenge string) (string, string, string) {
	t.Helper()
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": challenge, "origin": origin})
	rpHash := sha256.Sum256([]byte(rpID))
	var ad []byte
	ad = append(ad, rpHash[:]...)
	ad = append(ad, 0x05) // UP | UV
	ad = append(ad, 0, 0, 0, 0)
	cdHash := sha256.Sum256(cd)
	signed := append(append([]byte{}, ad...), cdHash[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(cd),
		base64.RawURLEncoding.EncodeToString(ad),
		base64.RawURLEncoding.EncodeToString(sig)
}

func doAuthJSON(t *testing.T, h http.Handler, method, path, bearer, stepUp string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return doAuthJSONFrom(t, h, method, path, "127.0.0.1:43210", "localhost:7681", "http://localhost:7681", "same-origin", bearer, stepUp, body, nil)
}

func doAuthJSONFrom(
	t *testing.T,
	h http.Handler,
	method, path, remoteAddr, host, origin, fetchSite, bearer, stepUp string,
	body any,
	extraHeaders map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http://"+host+path, &buf)
	req.RemoteAddr = remoteAddr
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if fetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", fetchSite)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if stepUp != "" {
		req.Header.Set("X-WebMux-Step-Up", stepUp)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPasskeyDirectSetupAndStepUpAPI(t *testing.T) {
	dir := t.TempDir()
	authSvc := auth.Open(dir, auth.Options{RPDisplayName: "WebMux", UserName: "alice@host"})
	t.Cleanup(authSvc.Close)
	m := session.NewManager(session.Options{})
	var revoked []string
	h := api.New(api.Deps{
		Config:  config.Config{Listen: "127.0.0.1:7681"},
		Auth:    authSvc,
		Manager: m,
		RevokePush: func(kind, id string) {
			revoked = append(revoked, kind+":"+id)
		},
	})

	// Unauthenticated /api/health returns 401 while uninitialized.
	if rec := doAuthJSON(t, h, http.MethodGet, "/api/health", "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/health before setup = %d, want 401", rec.Code)
	}
	// Public /api/auth/status reports uninitialized + direct loopback eligibility.
	rec := doAuthJSON(t, h, http.MethodGet, "/api/auth/status", "", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/status = %d", rec.Code)
	}
	var st contract.AuthStatusResponse
	_ = json.NewDecoder(rec.Body).Decode(&st)
	if st.State != contract.AuthUninitialized || !st.LocalDirect || !st.RequiresClaimCode || !st.RPIDValid || st.RPID != "localhost" {
		t.Fatalf("unexpected auth status: %+v", st)
	}

	grant, err := authSvc.SetupInfo()
	if err != nil {
		t.Fatal(err)
	}
	if res := doAuthJSON(t, h, http.MethodPost, "/api/auth/setup/passkey/begin", "", "", contract.SetupPasskeyBeginRequest{}); res.Code != http.StatusUnauthorized {
		t.Fatalf("missing claim: %d", res.Code)
	}
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/setup/passkey/begin", "", "", contract.SetupPasskeyBeginRequest{Code: grant.Code})
	if rec.Code != http.StatusOK {
		t.Fatalf("setup passkey begin = %d: %s", rec.Code, rec.Body.String())
	}
	var creation contract.WebAuthnCreationOptions
	_ = json.NewDecoder(rec.Body).Decode(&creation)

	key := newAPITestKey(t)
	cd, att := key.attest("localhost", "http://localhost:7681", creation.Challenge)
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/setup/passkey/finish", "", "", contract.PasskeyFinishRequest{
		ChallengeID:       creation.ChallengeID,
		Name:              "Test Browser",
		ClientDataJSON:    cd,
		AttestationObject: att,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup passkey finish = %d: %s", rec.Code, rec.Body.String())
	}
	var finished contract.SetupPasskeyFinishResponse
	_ = json.NewDecoder(rec.Body).Decode(&finished)
	if finished.SessionToken == "" || finished.Passkey.ID == "" {
		t.Fatalf("unexpected finish response: %+v", finished)
	}

	// Authenticated /api/health now returns 200.
	if rec := doAuthJSON(t, h, http.MethodGet, "/api/health", finished.SessionToken, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health after setup = %d", rec.Code)
	}

	// Pair creation without Step-Up must return 403 step_up_required.
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/pair/create", finished.SessionToken, "", contract.PairCreateRequest{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("pair/create without step-up = %d, want 403", rec.Code)
	}

	// Complete Step-Up and create a pairing code + API token.
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/step-up/begin", finished.SessionToken, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("step-up begin = %d", rec.Code)
	}
	var suOpts contract.WebAuthnAssertionOptions
	_ = json.NewDecoder(rec.Body).Decode(&suOpts)
	cd, ad, sig := key.assert(t, "localhost", "http://localhost:7681", suOpts.Challenge)
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/step-up/finish", finished.SessionToken, "", contract.AssertionFinishRequest{
		ChallengeID:       suOpts.ChallengeID,
		CredentialID:      base64.RawURLEncoding.EncodeToString(key.credID),
		ClientDataJSON:    cd,
		AuthenticatorData: ad,
		Signature:         sig,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("step-up finish = %d: %s", rec.Code, rec.Body.String())
	}
	var suRes contract.StepUpFinishResponse
	_ = json.NewDecoder(rec.Body).Decode(&suRes)

	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/pair/create", finished.SessionToken, suRes.StepUpToken, contract.PairCreateRequest{TargetURL: "https://mybox.ts.net"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("pair/create with step-up = %d: %s", rec.Code, rec.Body.String())
	}
	if err := authSvc.SetPassword("super-secret-pass"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	second, err := authSvc.LoginWithPassword("super-secret-pass", "Remote", "localhost", auth.ClientMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if rec := doAuthJSON(t, h, http.MethodDelete, "/api/auth/sessions/"+second.Session.ID, finished.SessionToken, "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remote session revoke = %d", rec.Code)
	}
	if len(revoked) != 1 || revoked[0] != "session:"+second.Session.ID {
		t.Fatalf("remote push revocation callback = %v", revoked)
	}

	// Logout revokes the session immediately.
	if rec := doAuthJSON(t, h, http.MethodPost, "/api/auth/logout", finished.SessionToken, "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	if rec := doAuthJSON(t, h, http.MethodGet, "/api/health", finished.SessionToken, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/health after logout = %d, want 401", rec.Code)
	}
	wantRevoked := "session:" + finished.Session.ID
	if len(revoked) != 2 || revoked[1] != wantRevoked {
		t.Fatalf("push revocation callback = %v, want %q", revoked, wantRevoked)
	}
}

func TestAccessKeyAndPasswordSetupSecurityBoundaries(t *testing.T) {
	dir := t.TempDir()
	authSvc := auth.Open(dir, auth.Options{RPDisplayName: "WebMux", UserName: "alice@host"})
	t.Cleanup(authSvc.Close)
	m := session.NewManager(session.Options{})
	h := api.New(api.Deps{
		Config:  config.Config{Listen: "127.0.0.1:7681"},
		Auth:    authSvc,
		Manager: m,
	})

	if err := authSvc.EnsureAccessKey(); err != nil {
		t.Fatal(err)
	}
	key := authSvc.AccessKey()
	for _, row := range []struct{ method, path string }{
		{"GET", "/api/health"}, {"POST", "/api/sessions"}, {"GET", "/ws/sessions"}, {"POST", "/api/auth/upgrade/password"}, {"POST", "/api/auth/setup/local-only"},
	} {
		for _, credential := range []string{"", "wrong"} {
			if rec := doAuthJSON(t, h, row.method, row.path, credential, "", nil); rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s = %d", row.method, row.path, rec.Code)
			}
		}
	}
	if rec := doAuthJSON(t, h, "GET", "/api/health", key, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("valid key: %d", rec.Code)
	}
	for _, path := range []string{"/ws/sessions", "/api/sessions"} {
		method := "POST"
		if path == "/ws/sessions" {
			method = "GET"
		}
		if res := doAuthJSONFrom(t, h, method, path, "127.0.0.1:5000", "localhost:7681", "", "same-origin", key, "", nil, nil); res.Code != http.StatusForbidden {
			t.Fatalf("missing origin %s: %d", path, res.Code)
		}
	}
	for _, headers := range []map[string]string{{"X-Forwarded-For": "203.0.113.10"}, {"Via": "1.1 proxy"}, {"Sec-Fetch-Site": "cross-site"}, {"Origin": ""}, {"Origin": "http://evil.example"}} {
		if rec := doAuthJSONFrom(t, h, "POST", "/api/auth/upgrade/password", "127.0.0.1:5000", "localhost:7681", "http://localhost:7681", "same-origin", key, "", nil, headers); rec.Code != http.StatusForbidden {
			t.Fatalf("upgrade %v: %d", headers, rec.Code)
		}
	}
	rec := doAuthJSON(t, h, http.MethodPost, "/api/auth/upgrade/password", key, "", contract.SetupPasswordRequest{Password: "super-secret-pass"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upgrade password: %d %s", rec.Code, rec.Body.String())
	}
	if res := doAuthJSON(t, h, "GET", "/api/health", key, "", nil); res.Code != http.StatusUnauthorized {
		t.Fatal("access key survived upgrade")
	}
	var upgraded contract.AuthLoginResponse
	_ = json.NewDecoder(rec.Body).Decode(&upgraded)
	if upgraded.SessionToken == "" {
		t.Fatal("expected sessionToken after upgrade")
	}

	// Unauthenticated loopback GET now returns 401; Bearer session succeeds.
	if rec := doAuthJSON(t, h, http.MethodGet, "/api/health", "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET after upgrade = %d, want 401", rec.Code)
	}
	if rec := doAuthJSON(t, h, http.MethodGet, "/api/health", upgraded.SessionToken, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("authenticated GET after upgrade = %d, want 200", rec.Code)
	}

	// Wrong Step-Up password must return 403 (not 401) so the active Bearer session stays intact.
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/step-up/password", upgraded.SessionToken, "", contract.StepUpPasswordRequest{Password: "wrong-pass"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong step-up password = %d, want 403", rec.Code)
	}
	var reasonErr contract.AuthReasonError
	_ = json.NewDecoder(rec.Body).Decode(&reasonErr)
	if reasonErr.Reason != "invalid_step_up" {
		t.Fatalf("wrong step-up reason = %q, want invalid_step_up", reasonErr.Reason)
	}

	// Password step-up authorizes sensitive operations such as API token creation.
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/step-up/password", upgraded.SessionToken, "", contract.StepUpPasswordRequest{Password: "super-secret-pass"})
	if rec.Code != http.StatusOK {
		t.Fatalf("password step-up = %d: %s", rec.Code, rec.Body.String())
	}
	var su contract.StepUpFinishResponse
	_ = json.NewDecoder(rec.Body).Decode(&su)
	rec = doAuthJSON(t, h, http.MethodPost, "/api/auth/tokens", upgraded.SessionToken, su.StepUpToken, contract.CreateAPITokenRequest{Name: "ci"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token with password step-up = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRemoteSetupRequiresClaimCodeAndLoopbackIPRedirects(t *testing.T) {
	dir := t.TempDir()
	authSvc := auth.Open(dir, auth.Options{RPDisplayName: "WebMux", UserName: "alice@host"})
	t.Cleanup(authSvc.Close)
	m := session.NewManager(session.Options{})
	h := api.New(api.Deps{
		Config:  config.Config{Listen: "0.0.0.0:7681"},
		Auth:    authSvc,
		Manager: m,
	})

	// 127.0.0.1 and [::1] page navigation redirects to localhost with no-store.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7681/?next=1", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Host = "127.0.0.1:7681"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "http://localhost:7681/?next=1" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("loopback IP redirect = %d Location=%q Cache-Control=%q", rec.Code, rec.Header().Get("Location"), rec.Header().Get("Cache-Control"))
	}
	req6 := httptest.NewRequest(http.MethodGet, "http://[::1]:7681/", nil)
	req6.RemoteAddr = "[::1]:45678"
	req6.Host = "[::1]:7681"
	rec6 := httptest.NewRecorder()
	h.ServeHTTP(rec6, req6)
	if rec6.Code != http.StatusTemporaryRedirect || rec6.Header().Get("Location") != "http://localhost:7681/" {
		t.Fatalf("IPv6 loopback redirect = %d Location=%q", rec6.Code, rec6.Header().Get("Location"))
	}

	// Remote client cannot initialize without the setup code.
	rec = doAuthJSONFrom(t, h, http.MethodPost, "/api/auth/setup/password", "192.168.1.50:5000", "192.168.1.10:7681", "http://192.168.1.10:7681", "same-origin", "", "", contract.SetupPasswordRequest{Password: "remote-pass-123"}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote password setup without code = %d, want 401", rec.Code)
	}

	// Remote client with the host setup code succeeds in one step.
	grant, err := authSvc.SetupInfo()
	if err != nil {
		t.Fatal(err)
	}
	rec = doAuthJSONFrom(t, h, http.MethodPost, "/api/auth/setup/password", "192.168.1.50:5000", "192.168.1.10:7681", "http://192.168.1.10:7681", "same-origin", "", "", contract.SetupPasswordRequest{Code: grant.DisplayCode, Password: "remote-pass-123"}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("remote password setup with code = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAuthSessionsRecordClientIPAndMetadata(t *testing.T) {
	dir := t.TempDir()
	authSvc := auth.Open(dir, auth.Options{RPDisplayName: "WebMux", UserName: "alice@host"})
	t.Cleanup(authSvc.Close)
	m := session.NewManager(session.Options{})
	h := api.New(api.Deps{
		Config:  config.Config{Listen: "0.0.0.0:7681", AllowedOrigins: []string{"https://mux.example.com"}},
		Auth:    authSvc,
		Manager: m,
	})

	grant, err := authSvc.SetupInfo()
	if err != nil {
		t.Fatal(err)
	}

	// Direct non-loopback client: spoofed proxy headers must be ignored.
	rec := doAuthJSONFrom(
		t, h, http.MethodPost, "/api/auth/setup/password",
		"192.168.1.50:5000", "192.168.1.10:7681", "http://192.168.1.10:7681", "same-origin",
		"", "",
		contract.SetupPasswordRequest{Code: grant.DisplayCode, Password: "strong-password-1", DeviceName: "Workstation"},
		map[string]string{
			"CF-Connecting-IP": "198.51.100.99",
			"X-Forwarded-For":  "203.0.113.99",
			"User-Agent":       "Mozilla/5.0 Chrome/131.0",
		},
	)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup password = %d: %s", rec.Code, rec.Body.String())
	}
	var first contract.AuthLoginResponse
	_ = json.NewDecoder(rec.Body).Decode(&first)
	if first.Session.AuthMethod != auth.AuthMethodPassword || first.Session.CreatedIP != "192.168.1.50" || first.Session.LastIP != "192.168.1.50" || first.Session.UserAgent != "Mozilla/5.0 Chrome/131.0" {
		t.Fatalf("first session = %+v", first.Session)
	}

	// Loopback proxy (e.g. cloudflared) records CF-Connecting-IP.
	rec = doAuthJSONFrom(
		t, h, http.MethodPost, "/api/auth/login/password",
		"127.0.0.1:5100", "mux.example.com", "https://mux.example.com", "same-origin",
		"", "",
		contract.PasswordLoginRequest{Password: "strong-password-1", DeviceName: "Phone via Tunnel"},
		map[string]string{
			"CF-Connecting-IP": "203.0.113.42",
			"X-Forwarded-For":  "10.0.0.1",
			"User-Agent":       "Mozilla/5.0 (iPhone) Safari/605.1",
		},
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("tunnel login = %d: %s", rec.Code, rec.Body.String())
	}
	var second contract.AuthLoginResponse
	_ = json.NewDecoder(rec.Body).Decode(&second)
	if second.Session.CreatedIP != "203.0.113.42" || second.Session.LastIP != "203.0.113.42" || second.Session.UserAgent != "Mozilla/5.0 (iPhone) Safari/605.1" {
		t.Fatalf("second session = %+v", second.Session)
	}

	// Subsequent authenticated request from a new forwarded IP via loopback proxy updates lastIp and keeps createdIp.
	rec = doAuthJSONFrom(
		t, h, http.MethodGet, "/api/auth/sessions",
		"127.0.0.1:5101", "mux.example.com", "https://mux.example.com", "same-origin",
		second.SessionToken, "",
		nil,
		map[string]string{
			"X-Forwarded-For": "198.51.100.7, 127.0.0.1",
			"User-Agent":      "Mozilla/5.0 (iPhone) Safari/605.1",
		},
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/sessions = %d: %s", rec.Code, rec.Body.String())
	}
	var list contract.SessionListResponse
	_ = json.NewDecoder(rec.Body).Decode(&list)
	if len(list.Sessions) != 2 {
		t.Fatalf("sessions len = %d, want 2", len(list.Sessions))
	}
	cur := list.Sessions[0]
	if !cur.Current || cur.ID != second.Session.ID || cur.CreatedIP != "203.0.113.42" || cur.LastIP != "198.51.100.7" {
		t.Fatalf("current session = %+v, want createdIp=203.0.113.42 lastIp=198.51.100.7", cur)
	}
	other := list.Sessions[1]
	if other.Current || other.ID != first.Session.ID || other.CreatedIP != "192.168.1.50" || other.LastIP != "192.168.1.50" {
		t.Fatalf("other session = %+v, want 192.168.1.50", other)
	}
}
