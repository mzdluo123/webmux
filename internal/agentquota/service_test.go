package agentquota

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile"
)

type stubQuotaAgent struct {
	name  string
	title string
	icon  string
	fn    func(ctx context.Context, env agentprofile.QuotaEnv) agentprofile.QuotaSnapshot
}

func (s *stubQuotaAgent) Profile() *agentprofile.Profile {
	return &agentprofile.Profile{Name: s.name, Title: s.title, Icon: s.icon}
}
func (s *stubQuotaAgent) Identify(agentprofile.Signals) (agentprofile.Identity, bool) {
	return agentprofile.Identity{}, false
}
func (s *stubQuotaAgent) InterruptKeys() [][]byte { return nil }
func (s *stubQuotaAgent) ProbeQuota(ctx context.Context, env agentprofile.QuotaEnv) agentprofile.QuotaSnapshot {
	return s.fn(ctx, env)
}

func TestServiceCachesCoalescesAndIsolatesCallerCancel(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 4)

	rem := 75.0
	used := 25.0
	reg := agentprofile.NewRegistry(&stubQuotaAgent{
		name: "alpha", title: "Alpha", icon: "alpha",
		fn: func(ctx context.Context, _ agentprofile.QuotaEnv) agentprofile.QuotaSnapshot {
			calls.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-gate:
			case <-ctx.Done():
				return agentprofile.QuotaSnapshot{Mode: agentprofile.QuotaModeExactQuota, Status: agentprofile.QuotaStatusUnavailable}
			}
			return agentprofile.QuotaSnapshot{
				Mode:   agentprofile.QuotaModeExactQuota,
				Status: agentprofile.QuotaStatusAvailable,
				Windows: []agentprofile.QuotaWindow{{
					ID: "5h", WindowMinutes: 300, UsedPercent: &used, RemainingPercent: &rem,
				}},
			}
		},
	})

	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc := New(Options{
		Agents: reg,
		TTL:    30 * time.Second,
		Now:    func() time.Time { return now },
	})

	ctxCancel, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var cancelledErr error
	wg.Go(func() {
		_, cancelledErr = svc.Inspect(ctxCancel, false)
	})
	<-started

	// Launch 3 concurrent peers, then cancel the first caller: shared flight must still succeed.
	reports := make([]Report, 3)
	errs := make([]error, 3)
	for i := range 3 {
		wg.Go(func() {
			reports[i], errs[i] = svc.Inspect(context.Background(), false)
		})
	}
	time.Sleep(30 * time.Millisecond)
	cancel()
	close(gate)
	wg.Wait()

	if cancelledErr == nil {
		t.Fatal("expected cancelled caller to receive error")
	}
	for i := range 3 {
		if errs[i] != nil || len(reports[i].Agents) != 1 || reports[i].Agents[0].Status != agentprofile.QuotaStatusAvailable {
			t.Fatalf("peer %d failed: %v %+v", i, errs[i], reports[i])
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("probe calls = %d, want 1", got)
	}

	// Second call within TTL hits memory cache.
	if _, err := svc.Inspect(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("cached call re-probed: calls = %d", got)
	}

	// Explicit refresh bypasses cache.
	if _, err := svc.Inspect(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("refresh call did not re-probe: calls = %d", got)
	}
}
