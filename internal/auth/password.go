package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	minPasswordLength = 8
	maxPasswordLength = 256

	argonTime    uint32 = 1
	argonMemory  uint32 = 64 * 1024
	argonThreads uint8  = 4
	argonKeyLen  uint32 = 32
	argonSaltLen        = 16
)

// PasswordRecord stores an Argon2id password hash and its derivation parameters.
type PasswordRecord struct {
	Salt      string `json:"salt"`
	Hash      string `json:"hash"`
	Time      uint32 `json:"time"`
	Memory    uint32 `json:"memory"`
	Threads   uint8  `json:"threads"`
	UpdatedAt string `json:"updatedAt"`
}

func validatePassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return fmt.Errorf("%w: password must not be blank", ErrInvalidInput)
	}
	if utf8.RuneCountInString(password) < minPasswordLength {
		return fmt.Errorf("%w: password must be at least %d characters", ErrInvalidInput, minPasswordLength)
	}
	if len(password) > maxPasswordLength {
		return fmt.Errorf("%w: password must be at most %d bytes", ErrInvalidInput, maxPasswordLength)
	}
	return nil
}

func (s *Service) withArgonSlot(fn func()) {
	if s.argonSem == nil {
		fn()
		return
	}
	s.argonSem <- struct{}{}
	defer func() { <-s.argonSem }()
	fn()
}

func (s *Service) hashPasswordBounded(password string, now time.Time) (*PasswordRecord, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	salt := make([]byte, argonSaltLen)
	_, _ = rand.Read(salt)
	var key []byte
	s.withArgonSlot(func() {
		key = argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	})
	return &PasswordRecord{
		Salt:      base64.RawURLEncoding.EncodeToString(salt),
		Hash:      base64.RawURLEncoding.EncodeToString(key),
		Time:      argonTime,
		Memory:    argonMemory,
		Threads:   argonThreads,
		UpdatedAt: now.UTC().Format(time.RFC3339Nano),
	}, nil
}

func (s *Service) verifyPasswordBounded(rec *PasswordRecord, password string) bool {
	if rec == nil || rec.Salt == "" || rec.Hash == "" || password == "" || len(password) > maxPasswordLength {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(rec.Salt)
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := base64.RawURLEncoding.DecodeString(rec.Hash)
	if err != nil || len(want) == 0 {
		return false
	}
	t := rec.Time
	mem := rec.Memory
	threads := rec.Threads
	if t == 0 || mem == 0 || threads == 0 {
		return false
	}
	var got []byte
	s.withArgonSlot(func() {
		got = argon2.IDKey([]byte(password), salt, t, mem, threads, uint32(len(want)))
	})
	return subtle.ConstantTimeCompare(got, want) == 1
}

// SetupPassword initializes authentication from uninitialized using a master
// password, commits auth.json, clears setup codes, and returns an initial session.
func (s *Service) SetupPassword(claimCode, password, deviceName, host string, client ...ClientMeta) (LoginResult, error) {
	if err := validatePassword(password); err != nil {
		return LoginResult{}, err
	}
	s.mu.Lock()
	if s.opts.Disabled {
		s.mu.Unlock()
		return LoginResult{}, ErrDisabled
	}
	if s.storageFailedLocked() {
		s.mu.Unlock()
		return LoginResult{}, ErrStorageUnavailable
	}
	if s.stateLocked() != StateUninitialized {
		s.mu.Unlock()
		return LoginResult{}, ErrAlreadyInitialized
	}
	now := s.now().UTC()
	if !s.matchSetupCodeLocked(claimCode, now) {
		s.mu.Unlock()
		return LoginResult{}, ErrInvalidSetupCode
	}
	s.mu.Unlock()

	rec, err := s.hashPasswordBounded(password, now)
	if err != nil {
		return LoginResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opts.Disabled {
		return LoginResult{}, ErrDisabled
	}
	if s.storageFailedLocked() {
		return LoginResult{}, ErrStorageUnavailable
	}
	if s.stateLocked() != StateUninitialized {
		return LoginResult{}, ErrAlreadyInitialized
	}
	now = s.now().UTC()
	if !s.matchSetupCodeLocked(claimCode, now) {
		return LoginResult{}, ErrInvalidSetupCode
	}
	rpID, _ := ValidateRPID(host)
	next := s.cloneDocLocked()
	next.V = storeVersion
	next.AccessKey = ""
	next.Mode = ModeProtected
	next.Password = rec
	sessionToken, sess := s.appendSessionLocked(&next, deviceName, rpID, AuthMethodPassword, firstClientMeta(client), now)
	if err := s.commitLocked(next); err != nil {
		return LoginResult{}, err
	}
	s.setup = nil
	s.challenges = map[string]challengeEntry{}
	return LoginResult{
		SessionToken:           sessionToken,
		Session:                toSessionInfo(sess, sess.ID),
		RecoveryCodesRemaining: s.remainingRecoveryLocked(),
	}, nil
}

// UpgradeWithPassword transitions a access_key instance into protected mode by
// setting a master password and minting an active browser session.
func (s *Service) UpgradeWithPassword(password, deviceName, host string, client ...ClientMeta) (LoginResult, error) {
	if err := validatePassword(password); err != nil {
		return LoginResult{}, err
	}
	s.mu.Lock()
	if s.opts.Disabled {
		s.mu.Unlock()
		return LoginResult{}, ErrDisabled
	}
	if s.storageFailedLocked() {
		s.mu.Unlock()
		return LoginResult{}, ErrStorageUnavailable
	}
	if s.stateLocked() != StateAccessKey {
		s.mu.Unlock()
		return LoginResult{}, ErrAccessKeyRequired
	}
	now := s.now().UTC()
	s.mu.Unlock()

	rec, err := s.hashPasswordBounded(password, now)
	if err != nil {
		return LoginResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opts.Disabled {
		return LoginResult{}, ErrDisabled
	}
	if s.storageFailedLocked() {
		return LoginResult{}, ErrStorageUnavailable
	}
	if s.stateLocked() != StateAccessKey {
		return LoginResult{}, ErrAccessKeyRequired
	}
	now = s.now().UTC()
	rpID, _ := ValidateRPID(host)
	next := s.cloneDocLocked()
	next.V = storeVersion
	next.AccessKey = ""
	next.Mode = ModeProtected
	next.Password = rec
	sessionToken, sess := s.appendSessionLocked(&next, deviceName, rpID, AuthMethodPassword, firstClientMeta(client), now)
	if err := s.commitLocked(next); err != nil {
		return LoginResult{}, err
	}
	s.setup = nil
	s.challenges = map[string]challengeEntry{}
	return LoginResult{
		SessionToken:           sessionToken,
		Session:                toSessionInfo(sess, sess.ID),
		RecoveryCodesRemaining: s.remainingRecoveryLocked(),
	}, nil
}

// LoginWithPassword verifies the master password and creates a browser session.
func (s *Service) LoginWithPassword(password, deviceName, host string, client ...ClientMeta) (LoginResult, error) {
	s.mu.Lock()
	if s.storageFailedLocked() {
		s.mu.Unlock()
		return LoginResult{}, ErrStorageUnavailable
	}
	if !s.hasCredentialsLocked() {
		s.mu.Unlock()
		return LoginResult{}, ErrNotInitialized
	}
	var snapshot *PasswordRecord
	if s.doc.Password != nil {
		cp := *s.doc.Password
		snapshot = &cp
	}
	s.mu.Unlock()

	if !s.verifyPasswordBounded(snapshot, password) {
		return LoginResult{}, ErrInvalidPassword
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageFailedLocked() {
		return LoginResult{}, ErrStorageUnavailable
	}
	if !s.hasCredentialsLocked() {
		return LoginResult{}, ErrNotInitialized
	}
	if s.doc.Password == nil || s.doc.Password.Hash != snapshot.Hash || s.doc.Password.Salt != snapshot.Salt {
		return LoginResult{}, ErrInvalidPassword
	}
	rpID, _ := ValidateRPID(host)
	now := s.now().UTC()
	next := s.cloneDocLocked()
	sessionToken, sess := s.appendSessionLocked(&next, deviceName, rpID, AuthMethodPassword, firstClientMeta(client), now)
	if err := s.commitLocked(next); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{
		SessionToken:           sessionToken,
		Session:                toSessionInfo(sess, sess.ID),
		RecoveryCodesRemaining: s.remainingRecoveryLocked(),
	}, nil
}

// StepUpWithPassword verifies the master password for an active session and
// mints a 5-minute step-up verification token.
func (s *Service) StepUpWithPassword(sessionID, password string) (StepUpResult, error) {
	s.mu.Lock()
	if s.storageFailedLocked() {
		s.mu.Unlock()
		return StepUpResult{}, ErrStorageUnavailable
	}
	if !s.hasCredentialsLocked() {
		s.mu.Unlock()
		return StepUpResult{}, ErrNotInitialized
	}
	var snapshot *PasswordRecord
	if s.doc.Password != nil {
		cp := *s.doc.Password
		snapshot = &cp
	}
	s.mu.Unlock()

	if !s.verifyPasswordBounded(snapshot, password) {
		return StepUpResult{}, ErrInvalidPassword
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageFailedLocked() {
		return StepUpResult{}, ErrStorageUnavailable
	}
	if s.doc.Password == nil || s.doc.Password.Hash != snapshot.Hash || s.doc.Password.Salt != snapshot.Salt {
		return StepUpResult{}, ErrInvalidPassword
	}
	now := s.now().UTC()
	s.prunePendingLocked(now)
	token := randomToken(24)
	exp := now.Add(stepUpTTL)
	s.stepUps[token] = stepUpEntry{sessionID: sessionID, expiresAt: exp}
	return StepUpResult{StepUpToken: token, ExpiresAt: exp}, nil
}

// SetPassword sets or replaces the master password on an initialized instance.
func (s *Service) SetPassword(newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	s.mu.Lock()
	if s.storageFailedLocked() {
		s.mu.Unlock()
		return ErrStorageUnavailable
	}
	if !s.hasCredentialsLocked() {
		s.mu.Unlock()
		return ErrNotInitialized
	}
	now := s.now().UTC()
	s.mu.Unlock()

	rec, err := s.hashPasswordBounded(newPassword, now)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageFailedLocked() {
		return ErrStorageUnavailable
	}
	if !s.hasCredentialsLocked() {
		return ErrNotInitialized
	}
	next := s.cloneDocLocked()
	next.V = storeVersion
	next.AccessKey = ""
	next.Mode = ModeProtected
	next.Password = rec
	return s.commitLocked(next)
}

// RemovePassword deletes the master password when at least one Passkey remains.
func (s *Service) RemovePassword() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.storageFailedLocked() {
		return ErrStorageUnavailable
	}
	if s.doc.Password == nil {
		return ErrNotFound
	}
	if len(s.doc.Passkeys) == 0 {
		return fmt.Errorf("%w: add a Passkey before removing the password", ErrInvalidInput)
	}
	next := s.cloneDocLocked()
	next.Password = nil
	return s.commitLocked(next)
}
