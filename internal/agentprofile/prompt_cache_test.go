package agentprofile

import (
	"testing"
	"time"
)

type stubTTLAgent struct {
	ttl func(string) time.Duration
}

func (stubTTLAgent) Profile() *Profile                 { return &Profile{Name: "stub"} }
func (stubTTLAgent) Identify(Signals) (Identity, bool) { return Identity{}, false }
func (stubTTLAgent) InterruptKeys() [][]byte           { return nil }
func (s stubTTLAgent) PromptCacheTTL(model string) time.Duration {
	return s.ttl(model)
}

type stubNoTTLAgent struct{}

func (stubNoTTLAgent) Profile() *Profile                 { return &Profile{Name: "plain"} }
func (stubNoTTLAgent) Identify(Signals) (Identity, bool) { return Identity{}, false }
func (stubNoTTLAgent) InterruptKeys() [][]byte           { return nil }

func TestPromptCacheTTL(t *testing.T) {
	if got := PromptCacheTTL(nil, "any"); got != 0 {
		t.Fatalf("nil agent TTL = %v, want 0", got)
	}
	if got := PromptCacheTTL(stubNoTTLAgent{}, "any"); got != 0 {
		t.Fatalf("plain agent TTL = %v, want 0", got)
	}
	a := stubTTLAgent{ttl: func(model string) time.Duration {
		switch model {
		case "negative":
			return -time.Minute
		case "zero":
			return 0
		default:
			return 5 * time.Minute
		}
	}}
	if got := PromptCacheTTL(a, ""); got != 5*time.Minute {
		t.Fatalf("default TTL = %v, want 5m", got)
	}
	if got := PromptCacheTTL(a, "negative"); got != 0 {
		t.Fatalf("negative TTL = %v, want 0", got)
	}
	if got := PromptCacheTTL(a, "zero"); got != 0 {
		t.Fatalf("zero TTL = %v, want 0", got)
	}
}
