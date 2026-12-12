package hostproxy

import (
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/push"
)

func TestRemoteCacheAlertSchedulerFiresCancelsAndSkipsInsideWindow(t *testing.T) {
	got := make(chan push.CacheExpiryAlert, 4)
	sched := newRemoteCacheAlertScheduler("gpu-1", "GPU Box", func(a push.CacheExpiryAlert) {
		got <- a
	})
	defer sched.stopAll()

	// 1) Subscribed session with remaining > warn fires once with host metadata.
	exp1 := time.Now().Add(1200 * time.Millisecond).UTC()
	s1 := contract.SessionInfo{
		ID:    "abcd2345",
		Title: "claude task",
		State: contract.SessionStateActive,
		View:  contract.ViewChat,
		Agent: &contract.SessionAgent{
			Name: "claudecode",
			PromptCache: &contract.PromptCache{
				TTLSeconds:        300,
				ExpiresAt:         &exp1,
				WarnBeforeSeconds: 1,
				AlertSubscribed:   true,
			},
		},
	}
	sched.observe(contract.SessionEvent{Type: "updated", Session: &s1})
	// Updating title without changing expiresAt keeps the timer and updates title.
	s1.Title = "claude task updated"
	sched.observe(contract.SessionEvent{Type: "updated", Session: &s1})

	select {
	case a := <-got:
		if a.HostID != "gpu-1" || a.HostName != "GPU Box" || a.SessionID != "abcd2345" || a.Title != "claude task updated" || a.WarnBeforeSeconds != 1 {
			t.Fatalf("unexpected remote cache alert: %+v", a)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for remote cache expiry alert")
	}

	// 2) Already inside warning window -> skip firing.
	exp2 := time.Now().Add(500 * time.Millisecond).UTC()
	s2 := s1
	s2.ID = "efgh6789"
	s2.Agent = &contract.SessionAgent{
		Name: "claudecode",
		PromptCache: &contract.PromptCache{
			TTLSeconds:        300,
			ExpiresAt:         &exp2,
			WarnBeforeSeconds: 1,
			AlertSubscribed:   true,
		},
	}
	sched.observe(contract.SessionEvent{Type: "updated", Session: &s2})
	select {
	case extra := <-got:
		t.Fatalf("unexpected alert inside warning window: %+v", extra)
	case <-time.After(250 * time.Millisecond):
	}

	// 3) Unsubscribing or removing before fire cancels timer.
	exp3 := time.Now().Add(1200 * time.Millisecond).UTC()
	s3 := s1
	s3.ID = "ijkl2345"
	s3.Agent = &contract.SessionAgent{
		Name: "claudecode",
		PromptCache: &contract.PromptCache{
			TTLSeconds:        300,
			ExpiresAt:         &exp3,
			WarnBeforeSeconds: 1,
			AlertSubscribed:   true,
		},
	}
	sched.observe(contract.SessionEvent{Type: "updated", Session: &s3})
	sched.observe(contract.SessionEvent{Type: "removed", ID: "ijkl2345"})
	select {
	case extra := <-got:
		t.Fatalf("unexpected alert after removal: %+v", extra)
	case <-time.After(350 * time.Millisecond):
	}
}
