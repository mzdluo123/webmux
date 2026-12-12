package hostproxy

import (
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/push"
)

type remoteCacheKey struct {
	expiresNano int64
	warnSeconds int
}

type remoteCacheTimer struct {
	key   remoteCacheKey
	gen   uint64
	title string
	fired bool
	timer *time.Timer
}

// remoteCacheAlertScheduler watches remote SessionInfo.Agent.PromptCache
// projections on the primary host and fires primary Web Push alerts before
// expiry. Remote hosts have no browser push subscriptions of their own.
type remoteCacheAlertScheduler struct {
	hostID   string
	hostName string
	emit     func(push.CacheExpiryAlert)
	now      func() time.Time

	mu      sync.Mutex
	gen     uint64
	entries map[string]*remoteCacheTimer
	closed  bool
}

func newRemoteCacheAlertScheduler(hostID, hostName string, emit func(push.CacheExpiryAlert)) *remoteCacheAlertScheduler {
	return &remoteCacheAlertScheduler{
		hostID:   hostID,
		hostName: hostName,
		emit:     emit,
		now:      time.Now,
		entries:  make(map[string]*remoteCacheTimer),
	}
}

func (s *remoteCacheAlertScheduler) observe(ev contract.SessionEvent) {
	if s == nil || s.emit == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	switch ev.Type {
	case "snapshot":
		present := make(map[string]bool, len(ev.Sessions))
		for _, info := range ev.Sessions {
			present[info.ID] = true
			s.syncLocked(info)
		}
		for id := range s.entries {
			if !present[id] {
				s.cancelLocked(id)
			}
		}
	case "created", "updated":
		if ev.Session != nil {
			s.syncLocked(*ev.Session)
		}
	case "removed":
		s.cancelLocked(ev.ID)
	}
}

func (s *remoteCacheAlertScheduler) syncLocked(info contract.SessionInfo) {
	if !isActiveRemoteSession(info) || info.View != contract.ViewChat || info.Agent == nil || info.Agent.PromptCache == nil {
		s.cancelLocked(info.ID)
		return
	}
	pc := info.Agent.PromptCache
	if !pc.AlertSubscribed || pc.ExpiresAt == nil {
		s.cancelLocked(info.ID)
		return
	}
	warnSecs := pc.WarnBeforeSeconds
	if warnSecs <= 0 {
		warnSecs = 60
	}
	key := remoteCacheKey{expiresNano: pc.ExpiresAt.UnixNano(), warnSeconds: warnSecs}
	if cur, ok := s.entries[info.ID]; ok && cur.key == key {
		cur.title = info.Title
		return
	}
	s.cancelLocked(info.ID)

	warn := time.Duration(warnSecs) * time.Second
	remaining := pc.ExpiresAt.Sub(s.now())
	entry := &remoteCacheTimer{
		key:   key,
		title: info.Title,
	}
	if remaining <= warn {
		// Already inside warning window: skip firing for this turn and record
		// the key so subsequent updates for the same anchor do not re-check.
		entry.fired = true
		s.entries[info.ID] = entry
		return
	}
	s.gen++
	gen := s.gen
	entry.gen = gen
	sessionID := info.ID
	expiresAt := *pc.ExpiresAt
	entry.timer = time.AfterFunc(remaining-warn, func() {
		s.fire(sessionID, gen, expiresAt, warnSecs)
	})
	s.entries[info.ID] = entry
}

func (s *remoteCacheAlertScheduler) fire(sessionID string, gen uint64, expiresAt time.Time, warnSecs int) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	cur, ok := s.entries[sessionID]
	if !ok || cur.gen != gen || cur.fired {
		s.mu.Unlock()
		return
	}
	cur.fired = true
	cur.timer = nil
	title := cur.title
	emit := s.emit
	s.mu.Unlock()

	if emit != nil {
		emit(push.CacheExpiryAlert{
			HostID:            s.hostID,
			HostName:          s.hostName,
			SessionID:         sessionID,
			Title:             title,
			ExpiresAt:         expiresAt,
			WarnBeforeSeconds: warnSecs,
		})
	}
}

func (s *remoteCacheAlertScheduler) cancelLocked(sessionID string) {
	if cur, ok := s.entries[sessionID]; ok {
		if cur.timer != nil {
			cur.timer.Stop()
		}
		delete(s.entries, sessionID)
	}
}

func (s *remoteCacheAlertScheduler) stopAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for id, cur := range s.entries {
		if cur.timer != nil {
			cur.timer.Stop()
		}
		delete(s.entries, id)
	}
}
