package auth

import (
	"errors"
	"testing"
	"time"
)

// ceremony issues a challenge and answers one. finish signs the response its
// own endpoint expects, so handing it another ceremony's challenge leaves only
// the server-side challenge entry to reject it.
type ceremony struct {
	name   string
	begin  func(t *testing.T) (id, challenge string)
	finish func(t *testing.T, id, challenge, origin string) error
}

const (
	challengeHost   = "localhost:7681"
	challengeOrigin = "http://localhost:7681"
)

type challengeFixture struct {
	svc *Service
	now time.Time
	key fakeKey
	// sessionID owns the session-bound ceremonies.
	sessionID string
}

// newChallengeFixture enrolls a synced passkey. Its counter stays at zero, so
// sign-count checks never catch a replay: only challenge handling can.
func newChallengeFixture(t *testing.T) *challengeFixture {
	t.Helper()
	f := &challengeFixture{now: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC), key: newFakeES256(t)}
	f.svc = Open(t.TempDir(), Options{RPDisplayName: "WebMux", UserName: "alice@host", Now: func() time.Time { return f.now }})
	t.Cleanup(f.svc.Close)
	grant, err := f.svc.SetupInfo()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := f.svc.BeginSetupPasskey(grant.Code, challengeHost)
	if err != nil {
		t.Fatal(err)
	}
	clientData, attestation := f.key.makeAttestation(t, "localhost", challengeOrigin, opts.Challenge, 0, true)
	setup, err := f.svc.FinishSetupPasskey(PasskeyFinishInput{
		ChallengeID: opts.ChallengeID, Name: "synced", Origin: challengeOrigin,
		ClientDataJSON: clientData, AttestationObject: attestation,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.sessionID = setup.Session.ID
	return f
}

func (f *challengeFixture) assertion(t *testing.T, id, challenge, origin string) AssertionFinishInput {
	t.Helper()
	clientData, authData, signature := f.key.makeAssertion(t, "localhost", origin, challenge, 0)
	return AssertionFinishInput{
		ChallengeID: id, CredentialID: f.key.credIDB64(), Origin: challengeOrigin,
		ClientDataJSON: clientData, AuthenticatorData: authData, Signature: signature,
	}
}

func (f *challengeFixture) registration(t *testing.T, id, challenge, origin string) PasskeyFinishInput {
	t.Helper()
	clientData, attestation := newFakeES256(t).makeAttestation(t, "localhost", origin, challenge, 0, true)
	return PasskeyFinishInput{
		ChallengeID: id, Name: "another", Origin: challengeOrigin,
		ClientDataJSON: clientData, AttestationObject: attestation,
	}
}

func (f *challengeFixture) ceremonies() []ceremony {
	return []ceremony{
		{
			name: "login",
			begin: func(t *testing.T) (string, string) {
				opts, err := f.svc.BeginLogin(challengeHost)
				if err != nil {
					t.Fatal(err)
				}
				return opts.ChallengeID, opts.Challenge
			},
			finish: func(t *testing.T, id, challenge, origin string) error {
				_, err := f.svc.FinishLogin(f.assertion(t, id, challenge, origin))
				return err
			},
		},
		{
			name: "step up",
			begin: func(t *testing.T) (string, string) {
				opts, err := f.svc.BeginStepUp(f.sessionID, challengeHost)
				if err != nil {
					t.Fatal(err)
				}
				return opts.ChallengeID, opts.Challenge
			},
			finish: func(t *testing.T, id, challenge, origin string) error {
				_, err := f.svc.FinishStepUp(f.sessionID, f.assertion(t, id, challenge, origin))
				return err
			},
		},
		{
			name: "add passkey",
			begin: func(t *testing.T) (string, string) {
				opts, err := f.svc.BeginAddPasskey(f.sessionID, challengeHost)
				if err != nil {
					t.Fatal(err)
				}
				return opts.ChallengeID, opts.Challenge
			},
			finish: func(t *testing.T, id, challenge, origin string) error {
				_, err := f.svc.FinishAddPasskey(f.sessionID, f.registration(t, id, challenge, origin))
				return err
			},
		},
		{
			name: "pair",
			begin: func(t *testing.T) (string, string) {
				grant, err := f.svc.CreatePairingCode(challengeOrigin)
				if err != nil {
					t.Fatal(err)
				}
				opts, err := f.svc.BeginPair(grant.Code, challengeHost)
				if err != nil {
					t.Fatal(err)
				}
				return opts.ChallengeID, opts.Challenge
			},
			finish: func(t *testing.T, id, challenge, origin string) error {
				_, _, err := f.svc.FinishPair(f.registration(t, id, challenge, origin))
				return err
			},
		},
	}
}

func TestChallengeExpires(t *testing.T) {
	f := newChallengeFixture(t)
	for _, c := range f.ceremonies() {
		t.Run(c.name, func(t *testing.T) {
			id, challenge := c.begin(t)
			f.now = f.now.Add(challengeTTL)
			if err := c.finish(t, id, challenge, challengeOrigin); err != nil {
				t.Fatalf("at the deadline: %v", err)
			}
			id, challenge = c.begin(t)
			f.now = f.now.Add(challengeTTL + time.Nanosecond)
			if err := c.finish(t, id, challenge, challengeOrigin); !errors.Is(err, ErrInvalidChallenge) {
				t.Fatalf("past the deadline: %v, want ErrInvalidChallenge", err)
			}
		})
	}
}

func TestChallengeIsSingleUse(t *testing.T) {
	f := newChallengeFixture(t)
	for _, c := range f.ceremonies() {
		t.Run(c.name+" after success", func(t *testing.T) {
			id, challenge := c.begin(t)
			if err := c.finish(t, id, challenge, challengeOrigin); err != nil {
				t.Fatal(err)
			}
			if err := c.finish(t, id, challenge, challengeOrigin); !errors.Is(err, ErrInvalidChallenge) {
				t.Fatalf("replay: %v, want ErrInvalidChallenge", err)
			}
		})
		t.Run(c.name+" after failure", func(t *testing.T) {
			id, challenge := c.begin(t)
			if err := c.finish(t, id, challenge, "https://evil.example"); err == nil || errors.Is(err, ErrInvalidChallenge) {
				t.Fatalf("foreign origin: %v, want a verification error", err)
			}
			if err := c.finish(t, id, challenge, challengeOrigin); !errors.Is(err, ErrInvalidChallenge) {
				t.Fatalf("retry on a spent challenge: %v, want ErrInvalidChallenge", err)
			}
		})
	}
}

func TestChallengeIsBoundToItsCeremony(t *testing.T) {
	f := newChallengeFixture(t)
	for _, issued := range f.ceremonies() {
		for _, used := range f.ceremonies() {
			if issued.name == used.name {
				continue
			}
			t.Run(issued.name+" used for "+used.name, func(t *testing.T) {
				id, challenge := issued.begin(t)
				if err := used.finish(t, id, challenge, challengeOrigin); !errors.Is(err, ErrInvalidChallenge) {
					t.Fatalf("got %v, want ErrInvalidChallenge", err)
				}
			})
		}
	}
}

func TestChallengeIsBoundToItsSession(t *testing.T) {
	f := newChallengeFixture(t)
	id, challenge := f.ceremonies()[0].begin(t)
	login, err := f.svc.FinishLogin(f.assertion(t, id, challenge, challengeOrigin))
	if err != nil {
		t.Fatal(err)
	}
	owner, other := f.sessionID, login.Session.ID

	stepUp, err := f.svc.BeginStepUp(owner, challengeHost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.FinishStepUp(other, f.assertion(t, stepUp.ChallengeID, stepUp.Challenge, challengeOrigin)); !errors.Is(err, ErrInvalidChallenge) {
		t.Errorf("step up from another session: %v, want ErrInvalidChallenge", err)
	}
	add, err := f.svc.BeginAddPasskey(owner, challengeHost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.FinishAddPasskey(other, f.registration(t, add.ChallengeID, add.Challenge, challengeOrigin)); !errors.Is(err, ErrInvalidChallenge) {
		t.Errorf("add passkey from another session: %v, want ErrInvalidChallenge", err)
	}
}

// Setup leaves the uninitialized state on success, so it gets its own cases.
func TestSetupChallengeExpiresAndIsSingleUse(t *testing.T) {
	f := &challengeFixture{now: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)}
	f.svc = Open(t.TempDir(), Options{RPDisplayName: "WebMux", UserName: "alice@host", Now: func() time.Time { return f.now }})
	defer f.svc.Close()
	begin := func() (string, string) {
		grant, err := f.svc.SetupInfo()
		if err != nil {
			t.Fatal(err)
		}
		opts, err := f.svc.BeginSetupPasskey(grant.Code, challengeHost)
		if err != nil {
			t.Fatal(err)
		}
		return opts.ChallengeID, opts.Challenge
	}
	finish := func(id, challenge, origin string) error {
		_, err := f.svc.FinishSetupPasskey(f.registration(t, id, challenge, origin))
		return err
	}

	id, challenge := begin()
	f.now = f.now.Add(challengeTTL + time.Nanosecond)
	if err := finish(id, challenge, challengeOrigin); !errors.Is(err, ErrInvalidChallenge) {
		t.Errorf("past the deadline: %v, want ErrInvalidChallenge", err)
	}
	id, challenge = begin()
	if err := finish(id, challenge, "https://evil.example"); err == nil || errors.Is(err, ErrInvalidChallenge) {
		t.Errorf("foreign origin: %v, want a verification error", err)
	}
	if err := finish(id, challenge, challengeOrigin); !errors.Is(err, ErrInvalidChallenge) {
		t.Errorf("retry on a spent challenge: %v, want ErrInvalidChallenge", err)
	}
	id, challenge = begin()
	f.now = f.now.Add(challengeTTL)
	if err := finish(id, challenge, challengeOrigin); err != nil {
		t.Errorf("at the deadline: %v", err)
	}
}
