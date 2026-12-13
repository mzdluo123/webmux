package hoststat

import (
	"math"
	"sync"
	"time"
)

const (
	windowsCPUWarmupInterval = 60 * time.Millisecond
	windowsCPUCacheWindow    = 500 * time.Millisecond
)

type windowsSystemTimes struct {
	idle   uint64
	kernel uint64
	user   uint64
}

// parseWindowsMemoryStatus converts MEMORYSTATUSEX byte counts into physical
// memory and pagefile (swap) figures. On Windows, ullTotalPageFile is the
// system commit limit (RAM + pagefile) and ullAvailPageFile is the remaining
// commit capacity; when a pagefile is configured, non-resident committed bytes
// above physical RAM usage are reported as swap usage.
func parseWindowsMemoryStatus(totalPhys, availPhys, totalPageFile, availPageFile uint64) (*Memory, *Swap) {
	var mem *Memory
	var physUsed uint64
	if totalPhys > 0 {
		avail := min(availPhys, totalPhys)
		mem = &Memory{Total: totalPhys, Available: avail}
		physUsed = totalPhys - avail
	}
	var swap *Swap
	if totalPageFile > totalPhys {
		swapTotal := totalPageFile - totalPhys
		availCommit := min(availPageFile, totalPageFile)
		commitUsed := totalPageFile - availCommit
		var swapUsed uint64
		if commitUsed > physUsed {
			swapUsed = min(commitUsed-physUsed, swapTotal)
		}
		swap = &Swap{Total: swapTotal, Used: swapUsed}
	}
	return mem, swap
}

// computeWindowsCPUPercent computes overall CPU utilization (0-100, rounded to
// 0.1%) between two GetSystemTimes readings. In Win32, kernel time includes
// idle time.
func computeWindowsCPUPercent(prev, cur windowsSystemTimes) (float64, bool) {
	if cur.idle < prev.idle || cur.kernel < prev.kernel || cur.user < prev.user {
		return 0, false
	}
	idleDelta := cur.idle - prev.idle
	kernelDelta := cur.kernel - prev.kernel
	userDelta := cur.user - prev.user
	total := kernelDelta + userDelta
	if total == 0 {
		return 0, false
	}
	if idleDelta >= total {
		return 0, true
	}
	busy := total - idleDelta
	pct := math.Round((float64(busy)/float64(total))*1000) / 10
	return min(max(pct, 0), 100), true
}

type windowsCPUSampler struct {
	readTimes func() (windowsSystemTimes, bool)
	now       func() time.Time
	sleep     func(time.Duration)

	mu        sync.Mutex
	havePrev  bool
	prev      windowsSystemTimes
	prevAt    time.Time
	haveValue bool
	lastPct   float64
}

func newWindowsCPUSampler(
	readTimes func() (windowsSystemTimes, bool),
	now func() time.Time,
	sleep func(time.Duration),
) *windowsCPUSampler {
	return &windowsCPUSampler{
		readTimes: readTimes,
		now:       now,
		sleep:     sleep,
	}
}

func (s *windowsCPUSampler) Read() *CPU {
	if s == nil || s.readTimes == nil {
		return nil
	}
	now := s.now()

	s.mu.Lock()
	havePrev := s.havePrev
	prev := s.prev
	prevAt := s.prevAt
	haveValue := s.haveValue
	lastPct := s.lastPct
	s.mu.Unlock()

	if havePrev && haveValue && now.Sub(prevAt) < windowsCPUCacheWindow {
		return &CPU{Percent: lastPct}
	}

	if !havePrev {
		first, ok := s.readTimes()
		if !ok {
			return nil
		}
		if s.sleep != nil {
			s.sleep(windowsCPUWarmupInterval)
		}
		second, ok := s.readTimes()
		if !ok {
			return nil
		}
		sampledAt := s.now()
		pct, valid := computeWindowsCPUPercent(first, second)
		s.mu.Lock()
		s.havePrev = true
		s.prev = second
		s.prevAt = sampledAt
		if valid {
			s.haveValue = true
			s.lastPct = pct
		}
		s.mu.Unlock()
		if !valid {
			return nil
		}
		return &CPU{Percent: pct}
	}

	cur, ok := s.readTimes()
	if !ok {
		if haveValue {
			return &CPU{Percent: lastPct}
		}
		return nil
	}
	sampledAt := s.now()
	pct, valid := computeWindowsCPUPercent(prev, cur)
	s.mu.Lock()
	s.prev = cur
	s.prevAt = sampledAt
	if valid {
		s.haveValue = true
		s.lastPct = pct
	}
	fallback := s.lastPct
	hasFallback := s.haveValue
	s.mu.Unlock()
	if valid {
		return &CPU{Percent: pct}
	}
	if hasFallback {
		return &CPU{Percent: fallback}
	}
	return nil
}
