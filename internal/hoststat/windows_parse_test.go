package hoststat

import (
	"testing"
	"time"
)

func TestParseWindowsMemoryStatus(t *testing.T) {
	const gib = uint64(1 << 30)

	mem, swap := parseWindowsMemoryStatus(32*gib, 12*gib, 40*gib, 18*gib)
	if mem == nil || mem.Total != 32*gib || mem.Available != 12*gib {
		t.Fatalf("unexpected memory: %+v", mem)
	}
	// physUsed = 20 GiB, commitUsed = 22 GiB => swapUsed = 2 GiB / 8 GiB.
	if swap == nil || swap.Total != 8*gib || swap.Used != 2*gib {
		t.Fatalf("unexpected swap: %+v", swap)
	}

	// Commit lower than physical usage clamps swap used to 0.
	_, swap = parseWindowsMemoryStatus(32*gib, 20*gib, 40*gib, 30*gib)
	if swap == nil || swap.Total != 8*gib || swap.Used != 0 {
		t.Fatalf("expected 0 swap used, got %+v", swap)
	}

	// Pagefile disabled reports nil swap.
	mem, swap = parseWindowsMemoryStatus(16*gib, 10*gib, 16*gib, 10*gib)
	if mem == nil || mem.Total != 16*gib || mem.Available != 10*gib {
		t.Fatalf("unexpected memory without pagefile: %+v", mem)
	}
	if swap != nil {
		t.Fatalf("expected nil swap when pagefile disabled, got %+v", swap)
	}

	// Zero physical total returns nil memory.
	if mem, _ := parseWindowsMemoryStatus(0, 0, 0, 0); mem != nil {
		t.Fatalf("expected nil memory for 0 total, got %+v", mem)
	}
}

func TestComputeWindowsCPUPercent(t *testing.T) {
	// Kernel includes idle: total = 60 + 40 = 100, idle = 75 => busy = 25 => 25.0%.
	pct, ok := computeWindowsCPUPercent(
		windowsSystemTimes{idle: 100, kernel: 200, user: 50},
		windowsSystemTimes{idle: 175, kernel: 260, user: 90},
	)
	if !ok || pct != 25 {
		t.Fatalf("got (%v, %v), want (25, true)", pct, ok)
	}

	// Fully idle system reports 0%.
	pct, ok = computeWindowsCPUPercent(
		windowsSystemTimes{idle: 10, kernel: 10, user: 0},
		windowsSystemTimes{idle: 60, kernel: 60, user: 0},
	)
	if !ok || pct != 0 {
		t.Fatalf("got (%v, %v), want (0, true)", pct, ok)
	}

	// Counter rollback or zero total delta is rejected.
	if _, ok := computeWindowsCPUPercent(
		windowsSystemTimes{idle: 50, kernel: 100, user: 10},
		windowsSystemTimes{idle: 40, kernel: 100, user: 10},
	); ok {
		t.Fatal("expected rollback sample to fail")
	}
	if _, ok := computeWindowsCPUPercent(
		windowsSystemTimes{idle: 10, kernel: 20, user: 30},
		windowsSystemTimes{idle: 10, kernel: 20, user: 30},
	); ok {
		t.Fatal("expected zero-delta sample to fail")
	}
}

func TestWindowsCPUSamplerCachesAndRefreshes(t *testing.T) {
	readings := []windowsSystemTimes{
		{idle: 100, kernel: 100, user: 0},
		{idle: 160, kernel: 180, user: 20}, // delta: idle=60, total=100 => 40%
		{idle: 190, kernel: 230, user: 70}, // delta: idle=30, total=100 => 70%
	}
	idx := 0
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	slept := 0

	sampler := newWindowsCPUSampler(
		func() (windowsSystemTimes, bool) {
			if idx >= len(readings) {
				return windowsSystemTimes{}, false
			}
			v := readings[idx]
			idx++
			return v, true
		},
		func() time.Time { return now },
		func(d time.Duration) {
			slept++
			now = now.Add(d)
		},
	)

	first := sampler.Read()
	if first == nil || first.Percent != 40 || slept != 1 {
		t.Fatalf("first read = %+v (slept=%d), want 40%% with 1 warmup sleep", first, slept)
	}

	// Within cache window: reuses cached value without calling readTimes again.
	now = now.Add(200 * time.Millisecond)
	cached := sampler.Read()
	if cached == nil || cached.Percent != 40 || idx != 2 {
		t.Fatalf("cached read = %+v (idx=%d), want cached 40%%", cached, idx)
	}

	// Past cache window: computes next delta without sleeping.
	now = now.Add(windowsCPUCacheWindow)
	refreshed := sampler.Read()
	if refreshed == nil || refreshed.Percent != 70 || slept != 1 {
		t.Fatalf("refreshed read = %+v (slept=%d), want 70%% without extra sleep", refreshed, slept)
	}
}
