package multiregistry

import (
	"context"
	"errors"
	"github.com/rainchan/webmux/internal/session"
	"testing"
)

func TestNativeResumeRejectsMismatchedBindingAndMissingAuth(t *testing.T) {
	b := TerminalBinding{"n1", "person", "terminal", "gen"}
	s, err := NewNativeTerminalResume(b)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	hits := 0
	auth := func(context.Context, TerminalBinding) (*session.Manager, error) {
		hits++
		return nil, errors.New("denied")
	}
	for _, wrong := range []TerminalBinding{
		{"n2", b.Principal, b.Terminal, b.RunGeneration},
		{b.Worker, "other", b.Terminal, b.RunGeneration},
		{b.Worker, b.Principal, "other", b.RunGeneration},
		{b.Worker, b.Principal, b.Terminal, "other"},
	} {
		if _, err := s.Attach(ctx, wrong, 0, auth); err == nil {
			t.Fatal("wrong binding")
		}
	}
	if _, err := s.Attach(ctx, b, 0, nil); err == nil {
		t.Fatal("missing auth")
	}
	if _, err := s.Attach(ctx, b, 0, auth); err == nil {
		t.Fatal("denied auth")
	}
	if hits != 1 {
		t.Fatal(hits)
	}
	if _, err := s.Attach(ctx, b, 0, func(context.Context, TerminalBinding) (*session.Manager, error) {
		s.Revoke()
		return &session.Manager{}, nil
	}); err == nil {
		t.Fatal("revoked while authorizing")
	}
	if _, err := s.Attach(ctx, b, 0, auth); err == nil || hits != 1 {
		t.Fatal("revocation not latched")
	}
}
