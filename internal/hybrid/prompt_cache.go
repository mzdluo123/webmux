package hybrid

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile"
)

const defaultPromptCacheWarnBefore = 60 * time.Second

// CacheExpiryAlert is emitted once per turn when an active hybrid session's
// subscribed prompt cache approaches expiration.
type CacheExpiryAlert struct {
	SessionID         string
	Title             string
	ExpiresAt         time.Time
	WarnBeforeSeconds int
}

// CacheAlertInput toggles per-session prompt cache expiry alerts.
type CacheAlertInput struct {
	ClientRequestID string
	Subscribed      bool
}

// SetCacheExpiryNotifier installs the optional push callback before serving.
// Nil disables push notifications while preserving countdown projections.
func (s *Service) SetCacheExpiryNotifier(fn func(CacheExpiryAlert)) {
	s.metadataMu.Lock()
	s.cacheExpiryNotifier = fn
	s.metadataMu.Unlock()
}

func (s *Service) notifyCacheExpiring(alert CacheExpiryAlert) {
	s.metadataMu.RLock()
	fn := s.cacheExpiryNotifier
	s.metadataMu.RUnlock()
	if fn != nil {
		fn(alert)
	}
}

// SetCacheAlert updates the active session's persistent prompt cache expiry
// alert subscription.
func (s *Service) SetCacheAlert(ctx context.Context, id string, in CacheAlertInput) error {
	_, err := command(ctx, s, id, in.ClientRequestID, "cache-alert", func(a *actor) (struct{}, error) {
		return struct{}{}, a.setCacheAlert(in.Subscribed)
	})
	return err
}

func (a *actor) currentModel() string {
	for _, opt := range a.chat.Config {
		if opt.Category == "model" || opt.ID == "model" {
			return opt.Value
		}
	}
	return ""
}

func (a *actor) promptCacheTTL() time.Duration {
	if a.svc.timing.cacheTTLOverride > 0 && agentprofile.PromptCacheTTL(a.cmd.Agent, a.currentModel()) > 0 {
		return a.svc.timing.cacheTTLOverride
	}
	return agentprofile.PromptCacheTTL(a.cmd.Agent, a.currentModel())
}

func (a *actor) promptCacheWarnBefore() time.Duration {
	if a.svc.timing.cacheWarnBefore > 0 {
		return a.svc.timing.cacheWarnBefore
	}
	return defaultPromptCacheWarnBefore
}

func durationSecondsCeil(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int(math.Ceil(d.Seconds()))
}

func (a *actor) stopCacheAlertTimer() {
	a.cacheAlertGen++
	if a.cacheAlertTimer != nil {
		a.cacheAlertTimer.Stop()
		a.cacheAlertTimer = nil
	}
}

func (a *actor) clearPromptCacheAnchor() {
	a.stopCacheAlertTimer()
	if a.cacheExpiresAt != nil || a.cacheAnchorTurnID != "" {
		a.cacheExpiresAt = nil
		a.cacheAnchorTurnID = ""
		a.dirty = true
	}
}

func (a *actor) anchorPromptCache(turnID string, endedAt time.Time) {
	ttl := a.promptCacheTTL()
	if ttl <= 0 {
		a.clearPromptCacheAnchor()
		return
	}
	expires := endedAt.UTC().Add(ttl)
	a.cacheExpiresAt = &expires
	a.cacheAnchorTurnID = turnID
	a.dirty = true
	a.armCacheAlertTimer()
}

func (a *actor) armCacheAlertTimer() {
	a.stopCacheAlertTimer()
	if !a.cacheAlertSubscribed || a.cacheExpiresAt == nil {
		return
	}
	if a.stopped || a.isClosing() || a.state != StateActive || a.side != SideACP || a.opening || a.turn != nil {
		return
	}
	if a.cacheAnchorTurnID != "" && a.cacheAlertFiredTurnID == a.cacheAnchorTurnID {
		return
	}
	warn := a.promptCacheWarnBefore()
	remaining := time.Until(*a.cacheExpiresAt)
	// When already inside the warning window, skip pushing for this turn to
	// avoid an abrupt immediate notification while the countdown is visible.
	if remaining <= warn {
		return
	}
	delay := remaining - warn
	gen := a.cacheAlertGen
	turnID := a.cacheAnchorTurnID
	expiresAt := *a.cacheExpiresAt
	a.cacheAlertTimer = time.AfterFunc(delay, func() {
		a.post(func() {
			a.fireCacheAlert(gen, turnID, expiresAt)
		})
	})
}

func (a *actor) fireCacheAlert(gen uint64, turnID string, expiresAt time.Time) {
	if gen != a.cacheAlertGen || !a.cacheAlertSubscribed {
		return
	}
	a.cacheAlertTimer = nil
	if a.stopped || a.isClosing() || a.state != StateActive || a.side != SideACP || a.opening || a.turn != nil {
		return
	}
	if a.cacheExpiresAt == nil || !a.cacheExpiresAt.Equal(expiresAt) {
		return
	}
	if turnID != "" && a.cacheAlertFiredTurnID == turnID {
		return
	}
	a.cacheAlertFiredTurnID = turnID
	title := a.title
	if a.shell != nil {
		if shellTitle := a.shell.Info().Title; shellTitle != "" {
			title = shellTitle
		}
	}
	a.svc.notifyCacheExpiring(CacheExpiryAlert{
		SessionID:         a.id,
		Title:             title,
		ExpiresAt:         expiresAt,
		WarnBeforeSeconds: durationSecondsCeil(a.promptCacheWarnBefore()),
	})
}

func (a *actor) currentPromptCache(effectiveState State) *PromptCache {
	if effectiveState != StateActive {
		return nil
	}
	ttl := a.promptCacheTTL()
	if ttl <= 0 {
		return nil
	}
	pc := &PromptCache{
		TTLSeconds:        durationSecondsCeil(ttl),
		WarnBeforeSeconds: durationSecondsCeil(a.promptCacheWarnBefore()),
		AlertSubscribed:   a.cacheAlertSubscribed,
	}
	if a.side == SideACP && !a.opening && a.turn == nil && a.cacheExpiresAt != nil {
		exp := *a.cacheExpiresAt
		pc.ExpiresAt = &exp
	}
	return pc
}

func (a *actor) setCacheAlert(subscribed bool) error {
	switch {
	case a.state != StateActive || a.isClosing():
		return fmt.Errorf("%w: 会话已结束", ErrConflict)
	case a.switching != nil:
		return ErrSwitching
	case a.promptCacheTTL() <= 0:
		return ErrPromptCacheUnsupported
	}
	if a.cacheAlertSubscribed == subscribed {
		return nil
	}
	a.cacheAlertSubscribed = subscribed
	a.dirty = true
	if subscribed {
		a.armCacheAlertTimer()
	} else {
		a.stopCacheAlertTimer()
	}
	return nil
}
