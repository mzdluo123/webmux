package hybrid

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/attentionkind"
)

func TestPromptCacheCountdownAndAlertLifecycle(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	h.svc.timing.cacheTTLOverride = 450 * time.Millisecond
	h.svc.timing.cacheWarnBefore = 150 * time.Millisecond

	alerts := make(chan CacheExpiryAlert, 4)
	h.svc.SetCacheExpiryNotifier(func(a CacheExpiryAlert) {
		alerts <- a
	})

	s := h.create(h.claudeInput(SideACP, ""))
	id := s.Info().ID

	// Pre-first-turn projection exposes TTL and allows subscribing immediately.
	meta := h.svc.Metadata(id)
	if meta == nil || meta.PromptCache == nil || meta.PromptCache.ExpiresAt != nil || meta.PromptCache.AlertSubscribed || meta.PromptCache.TTLSeconds <= 0 {
		t.Fatalf("initial metadata promptCache = %+v", meta)
	}
	if err := h.svc.SetCacheAlert(context.Background(), id, CacheAlertInput{ClientRequestID: "cache-sub-1", Subscribed: true}); err != nil {
		t.Fatalf("SetCacheAlert(true): %v", err)
	}
	if st := h.chatState(id); st.PromptCache == nil || !st.PromptCache.AlertSubscribed {
		t.Fatalf("chatState promptCache after subscribe = %+v", st.PromptCache)
	}

	// First turn completes: anchor is set and alert fires once before expiry
	// while keeping the existing done attention untouched.
	chatTurn(t, h, id, "first turn")
	// Synchronize with the actor loop after EventTurnEnd so turnEnded and
	// flush() have published the updated PromptCache anchor.
	if st := h.chatState(id); st.PromptCache == nil || st.PromptCache.ExpiresAt == nil || !st.PromptCache.AlertSubscribed {
		t.Fatalf("post-turn chatState promptCache = %+v", st.PromptCache)
	}
	meta = h.svc.Metadata(id)
	if meta == nil || meta.PromptCache == nil || meta.PromptCache.ExpiresAt == nil || !meta.PromptCache.AlertSubscribed {
		t.Fatalf("post-turn promptCache = %+v", meta)
	}

	select {
	case got := <-alerts:
		if got.SessionID != id || !got.ExpiresAt.Equal(*meta.PromptCache.ExpiresAt) {
			t.Fatalf("unexpected cache alert: %+v (want session %s expires %v)", got, id, meta.PromptCache.ExpiresAt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first prompt cache expiry alert")
	}

	if info := s.Info(); info.Attention == nil || info.Attention.Kind != attentionkind.Done {
		t.Fatalf("attention mutated by cache alert: %+v", info.Attention)
	}

	// Same turn must not fire twice.
	select {
	case extra := <-alerts:
		t.Fatalf("duplicate cache alert for same turn: %+v", extra)
	case <-time.After(350 * time.Millisecond):
	}

	// Persistent subscription re-arms automatically on the second turn.
	chatTurn(t, h, id, "second turn")
	select {
	case got := <-alerts:
		if got.SessionID != id {
			t.Fatalf("second alert session = %s, want %s", got.SessionID, id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second-turn prompt cache alert")
	}
}

func TestPromptCacheAlertCancelledOnNewTurnAndSkippedInsideWarningWindow(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	h.svc.timing.cacheTTLOverride = 800 * time.Millisecond
	h.svc.timing.cacheWarnBefore = 350 * time.Millisecond

	alerts := make(chan CacheExpiryAlert, 4)
	h.svc.SetCacheExpiryNotifier(func(a CacheExpiryAlert) {
		alerts <- a
	})

	s := h.create(h.claudeInput(SideACP, ""))
	id := s.Info().ID

	// Finish a turn unsubscribed, wait until inside warning window, then subscribe:
	// deterministic rule skips pushing for this already-in-warning turn.
	chatTurn(t, h, id, "inside window")
	if st := h.chatState(id); st.PromptCache == nil || st.PromptCache.ExpiresAt == nil {
		t.Fatalf("post-turn chatState promptCache = %+v", st.PromptCache)
	}
	time.Sleep(500 * time.Millisecond)
	if err := h.svc.SetCacheAlert(context.Background(), id, CacheAlertInput{ClientRequestID: "cache-sub-win", Subscribed: true}); err != nil {
		t.Fatalf("SetCacheAlert(true): %v", err)
	}
	select {
	case got := <-alerts:
		t.Fatalf("unexpected immediate alert inside warning window: %+v", got)
	case <-time.After(450 * time.Millisecond):
	}

	// Next turn starts; unsubscribe before the 450ms delay elapses -> no alert.
	chatTurn(t, h, id, "cancel before fire")
	if err := h.svc.SetCacheAlert(context.Background(), id, CacheAlertInput{ClientRequestID: "cache-unsub-1", Subscribed: false}); err != nil {
		t.Fatalf("SetCacheAlert(false): %v", err)
	}
	select {
	case got := <-alerts:
		t.Fatalf("alert fired after unsubscribe: %+v", got)
	case <-time.After(550 * time.Millisecond):
	}
}

func TestPromptCacheUnsupportedAgentRejected(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	s := h.create(h.input("opencode", SideACP))
	id := s.Info().ID
	if meta := h.svc.Metadata(id); meta == nil || meta.PromptCache != nil {
		t.Fatalf("expected nil promptCache for opencode, got %+v", meta)
	}
	err := h.svc.SetCacheAlert(context.Background(), id, CacheAlertInput{ClientRequestID: "cache-unsup-1", Subscribed: true})
	if !errors.Is(err, ErrPromptCacheUnsupported) {
		t.Fatalf("SetCacheAlert err = %v, want ErrPromptCacheUnsupported", err)
	}
}
