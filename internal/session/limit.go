package session

import (
	"errors"
	"time"
)

// ensureCreateCapacity is called with createMu held and immediately before
// launch. The same mutex covers process startup and registration for both
// Create and CreateShell, so simultaneous requests cannot overshoot a limit.
// A finished ordinary terminal may keep its scrollback until a new terminal
// needs the slot. Never evict a live session or a driver-owned shell here.
func (m *Manager) ensureCreateCapacity() error {
	if m.options.MaxSessions <= 0 {
		return nil
	}
	for {
		m.mu.Lock()
		if m.stopped {
			m.mu.Unlock()
			return ErrShuttingDown
		}
		if len(m.sessions) < m.options.MaxSessions {
			m.mu.Unlock()
			return nil
		}

		var victim string
		var oldest time.Time
		for id, item := range m.sessions {
			if item.shell {
				continue
			}
			info := item.Info()
			if info.Status != StatusExited {
				continue
			}
			if victim == "" || info.LastActiveAt.Before(oldest) ||
				(info.LastActiveAt.Equal(oldest) && id < victim) {
				victim, oldest = id, info.LastActiveAt
			}
		}
		m.mu.Unlock()
		if victim == "" {
			return ErrSessionLimit
		}
		// Remove rechecks session identity and state under mu, and unregisters
		// the finished sidecar asynchronously. A concurrent explicit removal
		// can only have made more room; check the current count again.
		if err := m.Remove(victim); err != nil && !errors.Is(err, ErrNotFound) {
			return ErrSessionLimit
		}
	}
}
