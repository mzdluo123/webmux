package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// --- minimal CBOR encoder for test authenticators ---

func cborHead(major byte, n uint64) []byte {
	prefix := major << 5
	switch {
	case n < 24:
		return []byte{prefix | byte(n)}
	case n <= 0xff:
		return []byte{prefix | 24, byte(n)}
	case n <= 0xffff:
		out := make([]byte, 3)
		out[0] = prefix | 25
		binary.BigEndian.PutUint16(out[1:], uint16(n))
		return out
	default:
		out := make([]byte, 5)
		out[0] = prefix | 26
		binary.BigEndian.PutUint32(out[1:], uint32(n))
		return out
	}
}

func cborInt(v int64) []byte {
	if v >= 0 {
		return cborHead(0, uint64(v))
	}
	return cborHead(1, uint64(-1-v))
}

func cborBytes(b []byte) []byte {
	return append(cborHead(2, uint64(len(b))), b...)
}

func cborText(s string) []byte {
	return append(cborHead(3, uint64(len(s))), []byte(s)...)
}

type fakeKey struct {
	credID []byte
	alg    int64
	cose   []byte
	sign   func(msg []byte) ([]byte, error)
}

func newFakeES256(t *testing.T) fakeKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	x := make([]byte, 32)
	y := make([]byte, 32)
	priv.X.FillBytes(x)
	priv.Y.FillBytes(y)
	var cose []byte
	cose = append(cose, cborHead(5, 5)...)
	cose = append(cose, cborInt(1)...)
	cose = append(cose, cborInt(2)...) // EC2
	cose = append(cose, cborInt(3)...)
	cose = append(cose, cborInt(AlgES256)...)
	cose = append(cose, cborInt(-1)...)
	cose = append(cose, cborInt(1)...) // P-256
	cose = append(cose, cborInt(-2)...)
	cose = append(cose, cborBytes(x)...)
	cose = append(cose, cborInt(-3)...)
	cose = append(cose, cborBytes(y)...)
	credID := make([]byte, 16)
	_, _ = rand.Read(credID)
	return fakeKey{
		credID: credID,
		alg:    AlgES256,
		cose:   cose,
		sign: func(msg []byte) ([]byte, error) {
			d := sha256.Sum256(msg)
			return ecdsa.SignASN1(rand.Reader, priv, d[:])
		},
	}
}

func newFakeEd25519(t *testing.T) fakeKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var cose []byte
	cose = append(cose, cborHead(5, 4)...)
	cose = append(cose, cborInt(1)...)
	cose = append(cose, cborInt(1)...) // OKP
	cose = append(cose, cborInt(3)...)
	cose = append(cose, cborInt(AlgEdDSA)...)
	cose = append(cose, cborInt(-1)...)
	cose = append(cose, cborInt(6)...) // Ed25519
	cose = append(cose, cborInt(-2)...)
	cose = append(cose, cborBytes(pub)...)
	credID := make([]byte, 16)
	_, _ = rand.Read(credID)
	return fakeKey{
		credID: credID,
		alg:    AlgEdDSA,
		cose:   cose,
		sign: func(msg []byte) ([]byte, error) {
			return ed25519.Sign(priv, msg), nil
		},
	}
}

func newFakeRSA(t *testing.T) fakeKey {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	eBytes := []byte{0x01, 0x00, 0x01} // 65537
	var cose []byte
	cose = append(cose, cborHead(5, 4)...)
	cose = append(cose, cborInt(1)...)
	cose = append(cose, cborInt(3)...) // RSA
	cose = append(cose, cborInt(3)...)
	cose = append(cose, cborInt(AlgRS256)...)
	cose = append(cose, cborInt(-1)...)
	cose = append(cose, cborBytes(priv.N.Bytes())...)
	cose = append(cose, cborInt(-2)...)
	cose = append(cose, cborBytes(eBytes)...)
	credID := make([]byte, 16)
	_, _ = rand.Read(credID)
	return fakeKey{
		credID: credID,
		alg:    AlgRS256,
		cose:   cose,
		sign: func(msg []byte) ([]byte, error) {
			d := sha256.Sum256(msg)
			return rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, d[:])
		},
	}
}

func (k fakeKey) credIDB64() string {
	return base64.RawURLEncoding.EncodeToString(k.credID)
}

func (k fakeKey) makeAttestation(t *testing.T, rpID, origin, challenge string, signCount uint32, synced bool) (clientDataB64, attObjB64 string) {
	t.Helper()
	cdJSON, _ := json.Marshal(map[string]any{
		"type":      "webauthn.create",
		"challenge": challenge,
		"origin":    origin,
	})
	rpHash := sha256.Sum256([]byte(rpID))
	flags := flagUserPresent | flagUserVerified | flagAttestedData
	if synced {
		flags |= flagBackupEligible | flagBackupState
	}
	var authData []byte
	authData = append(authData, rpHash[:]...)
	authData = append(authData, flags)
	var cnt [4]byte
	binary.BigEndian.PutUint32(cnt[:], signCount)
	authData = append(authData, cnt[:]...)
	authData = append(authData, make([]byte, 16)...) // AAGUID
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(k.credID)))
	authData = append(authData, lenBuf[:]...)
	authData = append(authData, k.credID...)
	authData = append(authData, k.cose...)

	var attObj []byte
	attObj = append(attObj, cborHead(5, 3)...)
	attObj = append(attObj, cborText("fmt")...)
	attObj = append(attObj, cborText("none")...)
	attObj = append(attObj, cborText("attStmt")...)
	attObj = append(attObj, cborHead(5, 0)...)
	attObj = append(attObj, cborText("authData")...)
	attObj = append(attObj, cborBytes(authData)...)

	return base64.RawURLEncoding.EncodeToString(cdJSON), base64.RawURLEncoding.EncodeToString(attObj)
}

func (k fakeKey) makeAssertion(t *testing.T, rpID, origin, challenge string, signCount uint32) (cdB64, authDataB64, sigB64 string) {
	t.Helper()
	cdJSON, _ := json.Marshal(map[string]any{
		"type":      "webauthn.get",
		"challenge": challenge,
		"origin":    origin,
	})
	rpHash := sha256.Sum256([]byte(rpID))
	var authData []byte
	authData = append(authData, rpHash[:]...)
	authData = append(authData, flagUserPresent|flagUserVerified)
	var cnt [4]byte
	binary.BigEndian.PutUint32(cnt[:], signCount)
	authData = append(authData, cnt[:]...)

	cdHash := sha256.Sum256(cdJSON)
	signed := append(append([]byte{}, authData...), cdHash[:]...)
	sig, err := k.sign(signed)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(cdJSON),
		base64.RawURLEncoding.EncodeToString(authData),
		base64.RawURLEncoding.EncodeToString(sig)
}

func TestValidateRPID(t *testing.T) {
	valid := []struct{ in, want string }{
		{"localhost:7681", "localhost"},
		{"LOCALHOST", "localhost"},
		{"mybox.tail123.ts.net", "mybox.tail123.ts.net"},
		{"term.example.com:8443", "term.example.com"},
	}
	for _, tc := range valid {
		got, err := ValidateRPID(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ValidateRPID(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	invalid := []string{"", "127.0.0.1:7681", "[::1]:7681", "192.168.1.50:7681", "bad host", "-bad.example"}
	for _, in := range invalid {
		if got, err := ValidateRPID(in); err == nil {
			t.Fatalf("ValidateRPID(%q) unexpectedly succeeded with %q", in, got)
		}
	}
}

func TestOnboardingLoginPairStepUpRecoveryAndPAT(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 24, 1, 0, 0, 0, time.UTC)
	svc := Open(dir, Options{RPDisplayName: "WebMux Test", UserName: "alice@dev", Now: func() time.Time { return now }})
	defer svc.Close()

	// Fresh install enters uninitialized.
	st := svc.Status("localhost:7681")
	if st.State != StateUninitialized || !st.RPIDValid || st.RPID != "localhost" || st.HasPasskeyForRPID || st.HasPassword {
		t.Fatalf("unexpected initial status: %+v", st)
	}
	// IP literal reports RPIDValid=false.
	ipSt := svc.Status("127.0.0.1:7681")
	if ipSt.RPIDValid {
		t.Fatalf("expected 127.0.0.1 to have RPIDValid=false")
	}

	grant, err := svc.SetupInfo()
	if err != nil || grant.Code == "" || grant.DisplayCode == "" {
		t.Fatalf("SetupInfo failed: %+v, %v", grant, err)
	}
	if _, err := svc.BeginSetupPasskey("WRONG-CODE", "localhost:7681"); !errors.Is(err, ErrInvalidSetupCode) {
		t.Fatalf("expected ErrInvalidSetupCode, got %v", err)
	}

	// Register first passkey (ES256, synced 0->0 counter) using display code.
	esKey := newFakeES256(t)
	regOpts, err := svc.BeginSetupPasskey(grant.DisplayCode, "localhost:7681")
	if err != nil {
		t.Fatalf("BeginSetupPasskey failed: %v", err)
	}
	cd, att := esKey.makeAttestation(t, "localhost", "http://localhost:7681", regOpts.Challenge, 0, true)
	res, err := svc.FinishSetupPasskey(PasskeyFinishInput{
		ChallengeID:       regOpts.ChallengeID,
		Name:              "MacBook Chrome",
		Origin:            "http://localhost:7681",
		ClientDataJSON:    cd,
		AttestationObject: att,
		Transports:        []string{"internal", "hybrid"},
		DeviceName:        "Chrome on macOS",
	})
	if err != nil {
		t.Fatalf("FinishSetupPasskey failed: %v", err)
	}
	if res.SessionToken == "" || !res.Passkey.BackupState {
		t.Fatalf("unexpected setup result: %+v", res)
	}
	// Generate recovery codes explicitly on demand (Settings -> Security & Login).
	recoveryCodes, err := svc.RegenerateRecoveryCodes()
	if err != nil || len(recoveryCodes) != recoveryCodeCount {
		t.Fatalf("RegenerateRecoveryCodes failed: %v (%d codes)", err, len(recoveryCodes))
	}
	res.RecoveryCodes = recoveryCodes

	// Setup code must now be invalid / already initialized.
	if _, err := svc.BeginSetupPasskey(grant.Code, "localhost:7681"); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("expected ErrAlreadyInitialized after setup, got %v", err)
	}

	st = svc.Status("localhost:7681")
	if st.State != StateReady || !st.HasPasskeyForRPID || st.PasskeyCount != 1 {
		t.Fatalf("unexpected ready status: %+v", st)
	}

	// Bearer token authenticates as session principal.
	p, ok := svc.AuthenticateBearer(res.SessionToken)
	if !ok || p.Kind != PrincipalSession || p.SessionID != res.Session.ID {
		t.Fatalf("AuthenticateBearer failed: %+v, %v", p, ok)
	}

	// Step-up verification.
	suOpts, err := svc.BeginStepUp(p.SessionID, "localhost:7681")
	if err != nil {
		t.Fatalf("BeginStepUp failed: %v", err)
	}
	cd, ad, sig := esKey.makeAssertion(t, "localhost", "http://localhost:7681", suOpts.Challenge, 0)
	suRes, err := svc.FinishStepUp(p.SessionID, AssertionFinishInput{
		ChallengeID:       suOpts.ChallengeID,
		CredentialID:      esKey.credIDB64(),
		Origin:            "http://localhost:7681",
		ClientDataJSON:    cd,
		AuthenticatorData: ad,
		Signature:         sig,
	})
	if err != nil {
		t.Fatalf("FinishStepUp failed: %v", err)
	}
	if !svc.VerifyStepUp(p.SessionID, suRes.StepUpToken) {
		t.Fatalf("VerifyStepUp returned false")
	}

	// Cross-RP-ID pairing for https://mybox.ts.net with Ed25519 key (non-zero signCount).
	pairGrant, err := svc.CreatePairingCode("https://mybox.ts.net")
	if err != nil {
		t.Fatalf("CreatePairingCode failed: %v", err)
	}
	edKey := newFakeEd25519(t)
	pairOpts, err := svc.BeginPair(pairGrant.DisplayCode, "mybox.ts.net")
	if err != nil {
		t.Fatalf("BeginPair failed: %v", err)
	}
	cd, att = edKey.makeAttestation(t, "mybox.ts.net", "https://mybox.ts.net", pairOpts.Challenge, 1, false)
	pairLogin, pairPK, err := svc.FinishPair(PasskeyFinishInput{
		ChallengeID:       pairOpts.ChallengeID,
		Name:              "iPhone Safari",
		Origin:            "https://mybox.ts.net",
		ClientDataJSON:    cd,
		AttestationObject: att,
		DeviceName:        "Safari on iOS",
	})
	if err != nil {
		t.Fatalf("FinishPair failed: %v", err)
	}
	if pairPK.RPID != "mybox.ts.net" || pairLogin.SessionToken == "" {
		t.Fatalf("unexpected pair result: %+v %+v", pairPK, pairLogin)
	}
	// Pairing code must be single-use.
	if _, err := svc.BeginPair(pairGrant.Code, "mybox.ts.net"); !errors.Is(err, ErrInvalidPairingCode) {
		t.Fatalf("expected ErrInvalidPairingCode on reuse, got %v", err)
	}

	// Passkey login on mybox.ts.net with incremented signCount succeeds.
	loginOpts, err := svc.BeginLogin("mybox.ts.net")
	if err != nil {
		t.Fatalf("BeginLogin failed: %v", err)
	}
	cd, ad, sig = edKey.makeAssertion(t, "mybox.ts.net", "https://mybox.ts.net", loginOpts.Challenge, 2)
	if _, err := svc.FinishLogin(AssertionFinishInput{
		ChallengeID:       loginOpts.ChallengeID,
		CredentialID:      edKey.credIDB64(),
		Origin:            "https://mybox.ts.net",
		ClientDataJSON:    cd,
		AuthenticatorData: ad,
		Signature:         sig,
		DeviceName:        "Safari on iOS",
	}); err != nil {
		t.Fatalf("FinishLogin failed: %v", err)
	}

	// SignCount rollback (2 -> 2) must be rejected as clone anomaly.
	loginOpts, _ = svc.BeginLogin("mybox.ts.net")
	cd, ad, sig = edKey.makeAssertion(t, "mybox.ts.net", "https://mybox.ts.net", loginOpts.Challenge, 2)
	if _, err := svc.FinishLogin(AssertionFinishInput{
		ChallengeID:       loginOpts.ChallengeID,
		CredentialID:      edKey.credIDB64(),
		Origin:            "https://mybox.ts.net",
		ClientDataJSON:    cd,
		AuthenticatorData: ad,
		Signature:         sig,
	}); !errors.Is(err, ErrSignCountAnomaly) {
		t.Fatalf("expected ErrSignCountAnomaly, got %v", err)
	}

	// Add RS256 passkey on localhost.
	rsaKey := newFakeRSA(t)
	addOpts, err := svc.BeginAddPasskey(p.SessionID, "localhost:7681")
	if err != nil {
		t.Fatalf("BeginAddPasskey failed: %v", err)
	}
	cd, att = rsaKey.makeAttestation(t, "localhost", "http://localhost:7681", addOpts.Challenge, 0, false)
	addedPK, err := svc.FinishAddPasskey(p.SessionID, PasskeyFinishInput{
		ChallengeID:       addOpts.ChallengeID,
		Name:              "YubiKey RSA",
		Origin:            "http://localhost:7681",
		ClientDataJSON:    cd,
		AttestationObject: att,
	})
	if err != nil {
		t.Fatalf("FinishAddPasskey RS256 failed: %v", err)
	}
	// Login with RS256 key.
	loginOpts, _ = svc.BeginLogin("localhost:7681")
	cd, ad, sig = rsaKey.makeAssertion(t, "localhost", "http://localhost:7681", loginOpts.Challenge, 0)
	if _, err := svc.FinishLogin(AssertionFinishInput{
		ChallengeID:       loginOpts.ChallengeID,
		CredentialID:      rsaKey.credIDB64(),
		Origin:            "http://localhost:7681",
		ClientDataJSON:    cd,
		AuthenticatorData: ad,
		Signature:         sig,
	}); err != nil {
		t.Fatalf("RS256 FinishLogin failed: %v", err)
	}

	// Recovery code login consumes the code once.
	recRes, err := svc.LoginWithRecoveryCode(res.RecoveryCodes[0], "Recovery Browser", "localhost:7681")
	if err != nil || recRes.RecoveryCodesRemaining != recoveryCodeCount-1 {
		t.Fatalf("LoginWithRecoveryCode failed: %+v, %v", recRes, err)
	}
	if _, err := svc.LoginWithRecoveryCode(res.RecoveryCodes[0], "Replay", "localhost:7681"); !errors.Is(err, ErrInvalidRecovery) {
		t.Fatalf("expected ErrInvalidRecovery on replay, got %v", err)
	}

	// Named API Token (PAT) create, authenticate, revoke.
	pat, err := svc.CreateAPIToken("ci-script", 7)
	if err != nil || pat.Token == "" {
		t.Fatalf("CreateAPIToken failed: %+v, %v", pat, err)
	}
	patPrincipal, ok := svc.AuthenticateBearer(pat.Token)
	if !ok || patPrincipal.Kind != PrincipalAPIToken || patPrincipal.TokenID != pat.Info.ID {
		t.Fatalf("PAT auth failed: %+v, %v", patPrincipal, ok)
	}
	if err := svc.RevokeAPIToken(pat.Info.ID); err != nil {
		t.Fatalf("RevokeAPIToken failed: %v", err)
	}
	if _, ok := svc.AuthenticateBearer(pat.Token); ok {
		t.Fatalf("revoked PAT still authenticated")
	}

	// Revoke other sessions invalidates phone session but keeps desktop session.
	removed, err := svc.RevokeOtherSessions(p.SessionID)
	if err != nil || removed < 2 {
		t.Fatalf("RevokeOtherSessions = (%d, %v)", removed, err)
	}
	if _, ok := svc.AuthenticateBearer(pairLogin.SessionToken); ok {
		t.Fatalf("revoked phone session still authenticated")
	}
	if _, ok := svc.AuthenticateBearer(res.SessionToken); !ok {
		t.Fatalf("current session unexpectedly revoked")
	}

	// Rename and delete passkey.
	if _, err := svc.RenamePasskey(addedPK.ID, "Office YubiKey"); err != nil {
		t.Fatalf("RenamePasskey failed: %v", err)
	}
	if err := svc.DeletePasskey(addedPK.ID, false); err != nil {
		t.Fatalf("DeletePasskey failed: %v", err)
	}

	// Reopen from disk and verify persistence survived restart.
	svc.Close()
	reopened := Open(dir, Options{Now: func() time.Time { return now }})
	defer reopened.Close()
	if reopened.State() != StateReady {
		t.Fatalf("reopened state = %q, want ready", reopened.State())
	}
	if _, ok := reopened.AuthenticateBearer(res.SessionToken); !ok {
		t.Fatalf("session did not persist across restart")
	}

	// Reset clears everything and returns to uninitialized.
	resetGrant, err := reopened.Reset()
	if err != nil || resetGrant.Code == "" || reopened.State() != StateUninitialized {
		t.Fatalf("Reset failed: %+v, %v, state=%q", resetGrant, err, reopened.State())
	}
	if _, ok := reopened.AuthenticateBearer(res.SessionToken); ok {
		t.Fatalf("old session survived Reset")
	}
}

func TestFailClosedOnCorruptAuthStore(t *testing.T) {
	dir := t.TempDir()
	authPath := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(authPath, []byte("{corrupt json"), 0600); err != nil {
		t.Fatal(err)
	}
	svc := Open(dir, Options{})
	defer svc.Close()

	if svc.State() != StateStorageError || svc.Ready() {
		t.Fatalf("expected fail-closed storage_error, got state=%q ready=%v", svc.State(), svc.Ready())
	}
	if _, err := svc.SetupInfo(); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("corrupt store must not allow onboarding setup, got %v", err)
	}
	if _, ok := svc.AuthenticateBearer("anything"); ok {
		t.Fatalf("corrupt store must reject all bearer tokens")
	}
	// Original corrupt file must still be preserved on disk.
	raw, err := os.ReadFile(authPath)
	if err != nil || string(raw) != "{corrupt json" {
		t.Fatalf("corrupt file was modified or removed: %q, %v", string(raw), err)
	}
	svc.Close()

	// Offline reset removes corrupt store so instance can re-initialize cleanly.
	if err := ResetOffline(dir); err != nil {
		t.Fatalf("ResetOffline failed: %v", err)
	}
	insp, err := Inspect(dir)
	if err != nil || insp.State != StateUninitialized {
		t.Fatalf("Inspect after ResetOffline = (%+v, %v)", insp, err)
	}
}

func TestAccessKeyAndPasswordLifecycle(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	svc := Open(dir, Options{RPDisplayName: "WebMux Test", UserName: "alice@dev", Now: func() time.Time { return now }})
	defer svc.Close()

	// Access key setup transitions uninitialized -> access_key without remote readiness.
	if err := svc.EnsureAccessKey(); err != nil {
		t.Fatalf("EnsureAccessKey failed: %v", err)
	}
	if svc.State() != StateAccessKey || svc.Ready() {
		t.Fatalf("after EnsureAccessKey: state=%q ready=%v", svc.State(), svc.Ready())
	}
	insp, err := Inspect(dir)
	if err != nil || insp.State != StateAccessKey || insp.HasPassword {
		t.Fatalf("Inspect access_key = (%+v, %v)", insp, err)
	}

	// Upgrade access_key -> ready with master password.
	if _, err := svc.UpgradeWithPassword("short", "Browser", "localhost:7681"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short password error = %v, want ErrInvalidInput", err)
	}
	upgraded, err := svc.UpgradeWithPassword("correct-horse-battery", "Chrome on Linux", "localhost:7681")
	if err != nil {
		t.Fatalf("UpgradeWithPassword failed: %v", err)
	}
	if svc.State() != StateReady || !svc.Ready() || upgraded.SessionToken == "" {
		t.Fatalf("after UpgradeWithPassword: state=%q ready=%v token=%q", svc.State(), svc.Ready(), upgraded.SessionToken)
	}

	// Login with password (wrong then right).
	if _, err := svc.LoginWithPassword("wrong-password", "Phone", "192.168.1.10:7681"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("wrong password = %v, want ErrInvalidPassword", err)
	}
	loggedIn, err := svc.LoginWithPassword("correct-horse-battery", "Phone", "192.168.1.10:7681")
	if err != nil || loggedIn.SessionToken == "" {
		t.Fatalf("LoginWithPassword failed: %+v, %v", loggedIn, err)
	}

	// Password step-up works for password-only accounts.
	su, err := svc.StepUpWithPassword(loggedIn.Session.ID, "correct-horse-battery")
	if err != nil || !svc.VerifyStepUp(loggedIn.Session.ID, su.StepUpToken) {
		t.Fatalf("StepUpWithPassword failed: %+v, %v", su, err)
	}

	// Removing password while no passkeys exist is rejected.
	if err := svc.RemovePassword(); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("RemovePassword without passkeys = %v, want ErrInvalidInput", err)
	}

	// Adding a Passkey to a password-only account initializes UserHandle automatically.
	esKey := newFakeES256(t)
	addOpts, err := svc.BeginAddPasskey(loggedIn.Session.ID, "localhost:7681")
	if err != nil || addOpts.UserID == "" {
		t.Fatalf("BeginAddPasskey on password-only account: %+v, %v", addOpts, err)
	}
	cd, att := esKey.makeAttestation(t, "localhost", "http://localhost:7681", addOpts.Challenge, 0, true)
	pk, err := svc.FinishAddPasskey(loggedIn.Session.ID, PasskeyFinishInput{
		ChallengeID:       addOpts.ChallengeID,
		Name:              "Laptop",
		Origin:            "http://localhost:7681",
		ClientDataJSON:    cd,
		AttestationObject: att,
	})
	if err != nil || pk.ID == "" {
		t.Fatalf("FinishAddPasskey failed: %+v, %v", pk, err)
	}

	// Now removing the password succeeds because a Passkey remains.
	if err := svc.RemovePassword(); err != nil {
		t.Fatalf("RemovePassword with passkey failed: %v", err)
	}
	if svc.Status("localhost:7681").HasPassword {
		t.Fatalf("expected HasPassword=false after RemovePassword")
	}

	// Re-adding password via SetPassword succeeds, then deleting the sole Passkey is allowed.
	if err := svc.SetPassword("another-strong-passphrase"); err != nil {
		t.Fatalf("SetPassword failed: %v", err)
	}
	if err := svc.DeletePasskey(pk.ID, false); err != nil {
		t.Fatalf("DeletePasskey while password exists failed: %v", err)
	}
	if svc.State() != StateReady || !svc.Status("localhost:7681").HasPassword {
		t.Fatalf("expected ready with password after deleting sole passkey")
	}
}

func TestLegacyV1AuthStoreBackwardCompat(t *testing.T) {
	dir := t.TempDir()
	key := newFakeES256(t)
	legacyJSON := `{
		"v": 1,
		"onboardingCompleted": true,
		"userHandle": "dXNlci1oYW5kbGU",
		"passkeys": [{
			"id": "` + key.credIDB64() + `",
			"rpId": "localhost",
			"name": "Legacy Laptop",
			"publicKeyCose": "` + base64.RawURLEncoding.EncodeToString(key.cose) + `",
			"alg": -7,
			"signCount": 1,
			"backupEligible": true,
			"backupState": true,
			"createdAt": "2026-11-24T00:00:00Z"
		}],
		"sessions": [],
		"recoveryCodes": [],
		"apiTokens": []
	}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	insp, err := Inspect(dir)
	if err != nil || insp.State != StateReady || insp.PasskeyCount != 1 {
		t.Fatalf("Inspect legacy v1 auth.json = (%+v, %v), want ready with 1 passkey", insp, err)
	}

	svc := Open(dir, Options{RPDisplayName: "WebMux", UserName: "alice@host"})
	defer svc.Close()
	if svc.State() != StateReady || !svc.Ready() || svc.StorageError() != nil {
		t.Fatalf("Open legacy v1 auth.json: state=%q ready=%v err=%v", svc.State(), svc.Ready(), svc.StorageError())
	}
}

func TestSetupPasswordClaimAndUpgradeWithPasskey(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 12, 2, 0, 0, 0, time.UTC)
	svc := Open(dir, Options{RPDisplayName: "WebMux", UserName: "alice@host", Now: func() time.Time { return now }})
	defer svc.Close()

	// Remote claim code enforcement on SetupPassword.
	if _, err := svc.SetupPassword("WRONG", "strong-password-1", "Browser", "localhost:7681"); !errors.Is(err, ErrInvalidSetupCode) {
		t.Fatalf("SetupPassword wrong claim = %v, want ErrInvalidSetupCode", err)
	}
	// Multi-byte UTF-8 password shorter than 8 runes must be rejected even if >8 bytes.
	if _, err := svc.SetupPassword("", "密码密码", "Browser", "localhost:7681"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short UTF-8 password = %v, want ErrInvalidInput", err)
	}

	// Access key -> UpgradeWithPasskey produces recovery codes and transitions to ready.
	if err := svc.EnsureAccessKey(); err != nil {
		t.Fatalf("EnsureAccessKey: %v", err)
	}
	opts, err := svc.BeginUpgradePasskey("localhost:7681")
	if err != nil {
		t.Fatalf("BeginUpgradePasskey: %v", err)
	}
	esKey := newFakeES256(t)
	cd, att := esKey.makeAttestation(t, "localhost", "http://localhost:7681", opts.Challenge, 0, true)
	upgraded, err := svc.FinishUpgradePasskey(PasskeyFinishInput{
		ChallengeID:       opts.ChallengeID,
		Name:              "Upgraded Passkey",
		Origin:            "http://localhost:7681",
		ClientDataJSON:    cd,
		AttestationObject: att,
		DeviceName:        "Chrome",
	})
	if err != nil {
		t.Fatalf("FinishUpgradePasskey: %v", err)
	}
	if upgraded.SessionToken == "" || len(upgraded.RecoveryCodes) != recoveryCodeCount || svc.State() != StateReady {
		t.Fatalf("unexpected upgrade result: %+v state=%q", upgraded, svc.State())
	}
}

func TestSessionDetailsTrackingAndSorting(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	svc := Open(dir, Options{RPDisplayName: "WebMux", UserName: "alice@host", Now: func() time.Time { return now }})
	defer svc.Close()

	// 1. Setup with password records authMethod, createdIp, lastIp, userAgent.
	setupMeta := ClientMeta{IP: "192.168.1.20", UserAgent: "Mozilla/5.0 Chrome/131.0"}
	grant, err := svc.SetupInfo()
	if err != nil {
		t.Fatal(err)
	}
	s1, err := svc.SetupPassword(grant.Code, "strong-password-123", "Chrome on macOS", "localhost:7681", setupMeta)
	if err != nil {
		t.Fatalf("SetupPassword: %v", err)
	}
	if s1.Session.AuthMethod != AuthMethodPassword || s1.Session.CreatedIP != "192.168.1.20" || s1.Session.LastIP != "192.168.1.20" || s1.Session.UserAgent != setupMeta.UserAgent {
		t.Fatalf("unexpected s1 metadata: %+v", s1.Session)
	}

	// 2. Second login from a different IP/UA at a later time.
	now = now.Add(10 * time.Minute)
	phoneMeta := ClientMeta{IP: "203.0.113.88", UserAgent: "Mozilla/5.0 (iPhone) Safari/605.1"}
	s2, err := svc.LoginWithPassword("strong-password-123", "Safari on iPhone", "mux.example.com", phoneMeta)
	if err != nil {
		t.Fatalf("LoginWithPassword: %v", err)
	}
	if s2.Session.AuthMethod != AuthMethodPassword || s2.Session.CreatedIP != "203.0.113.88" || s2.Session.LastIP != "203.0.113.88" {
		t.Fatalf("unexpected s2 metadata: %+v", s2.Session)
	}

	// 3. First IP change on s1 updates LastIP immediately while preserving CreatedIP.
	now = now.Add(5 * time.Second)
	if _, ok := svc.AuthenticateBearerWithMeta(s1.SessionToken, ClientMeta{IP: "100.64.0.9", UserAgent: "Mozilla/5.0 Chrome/132.0"}); !ok {
		t.Fatal("AuthenticateBearerWithMeta failed for s1")
	}
	// Rapid flap within 1 minute is rate-limited to avoid disk thrash.
	now = now.Add(10 * time.Second)
	if _, ok := svc.AuthenticateBearerWithMeta(s1.SessionToken, ClientMeta{IP: "100.64.0.10", UserAgent: "Mozilla/5.0 Chrome/132.0"}); !ok {
		t.Fatal("AuthenticateBearerWithMeta flap failed for s1")
	}

	// 4. ListSessions orders current session first, then most recently active first.
	listed, err := svc.ListSessions(s2.Session.ID)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed len = %d, want 2", len(listed))
	}
	if listed[0].ID != s2.Session.ID || !listed[0].Current {
		t.Fatalf("listed[0] = %+v, want current s2", listed[0])
	}
	if listed[1].ID != s1.Session.ID || listed[1].CreatedIP != "192.168.1.20" || listed[1].LastIP != "100.64.0.9" || listed[1].UserAgent != "Mozilla/5.0 Chrome/132.0" {
		t.Fatalf("listed[1] = %+v, want updated s1 with rate-limited flap ignored", listed[1])
	}

	// 5. After cooldown, IP change is recorded and persisted across reopen.
	now = now.Add(2 * time.Minute)
	if _, ok := svc.AuthenticateBearerWithMeta(s1.SessionToken, ClientMeta{IP: "100.64.0.10", UserAgent: "Mozilla/5.0 Chrome/132.0"}); !ok {
		t.Fatal("AuthenticateBearerWithMeta after cooldown failed")
	}
	svc.Close()

	reopened := Open(dir, Options{RPDisplayName: "WebMux", UserName: "alice@host", Now: func() time.Time { return now }})
	defer reopened.Close()
	afterReopen, err := reopened.ListSessions("")
	if err != nil {
		t.Fatalf("reopened ListSessions: %v", err)
	}
	if len(afterReopen) != 2 || afterReopen[0].ID != s1.Session.ID || afterReopen[0].LastIP != "100.64.0.10" || afterReopen[0].CreatedIP != "192.168.1.20" {
		t.Fatalf("reopened sessions = %+v, want s1 first with LastIP 100.64.0.10", afterReopen)
	}
}

func TestLegacySessionBackfillsMetadataOnAuth(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	token := "legacy-session-secret-token"
	legacyJSON := `{
		"v": 1,
		"mode": "protected",
		"password": {
			"salt": "c2FsdHNhbHRzYWx0c2FsdA",
			"hash": "aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g",
			"time": 1,
			"memory": 65536,
			"threads": 4,
			"updatedAt": "2026-12-01T00:00:00Z"
		},
		"passkeys": [],
		"sessions": [{
			"id": "sess_legacy_1",
			"tokenHash": "` + hashSecret(token) + `",
			"name": "Chrome on Linux",
			"rpId": "localhost",
			"createdAt": "2026-12-13T09:59:00Z",
			"lastUsedAt": "2026-12-13T09:59:00Z",
			"expiresAt": "2027-01-12T09:59:00Z"
		}],
		"recoveryCodes": [],
		"apiTokens": []
	}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := Open(dir, Options{RPDisplayName: "WebMux", UserName: "alice@host", Now: func() time.Time { return now }})
	defer svc.Close()

	// Legacy session missing LastIP/UserAgent backfills immediately on first auth.
	if _, ok := svc.AuthenticateBearerWithMeta(token, ClientMeta{IP: "127.0.0.1", UserAgent: "Mozilla/5.0 Firefox/133.0"}); !ok {
		t.Fatal("AuthenticateBearerWithMeta failed for legacy session")
	}
	sessions, err := svc.ListSessions("sess_legacy_1")
	if err != nil || len(sessions) != 1 {
		t.Fatalf("ListSessions = (%+v, %v)", sessions, err)
	}
	if sessions[0].LastIP != "127.0.0.1" || sessions[0].UserAgent != "Mozilla/5.0 Firefox/133.0" || sessions[0].CreatedIP != "" {
		t.Fatalf("backfilled legacy session = %+v", sessions[0])
	}
}

func TestAccessKeyMigration(t *testing.T) {
	for _, legacy := range []bool{true, false} {
		dir := t.TempDir()
		if legacy {
			if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"v":1,"mode":"local_only","passkeys":[],"sessions":[],"recoveryCodes":[],"apiTokens":[]}`), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s := Open(dir, Options{})
		if _, ok := s.AuthenticateBearer(""); ok {
			t.Fatal("empty credential accepted")
		}
		if err := s.EnsureAccessKey(); err != nil {
			t.Fatal(err, s.StorageError())
		}
		key := s.AccessKey()
		if len(key) != 43 {
			t.Fatal("unexpected key length")
		}
		s.Close()
		s = Open(dir, Options{})
		if err := s.EnsureAccessKey(); err != nil || s.AccessKey() != key {
			t.Fatal("key changed on restart", err)
		}
		if _, ok := s.AuthenticateBearer(key); !ok {
			t.Fatal("key rejected")
		}
		s.Close()
	}
}
