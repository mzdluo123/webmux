package agy

import (
	"context"
	"time"

	"github.com/rainchan/webmux/internal/agent/agy/history"
	ap "github.com/rainchan/webmux/internal/agentprofile"
)

// ProbeQuota aggregates offline 5h and 7d local token and turn usage from
// Antigravity CLI SQLite conversation stores.
func (adapter) ProbeQuota(ctx context.Context, env ap.QuotaEnv) ap.QuotaSnapshot {
	out := ap.QuotaSnapshot{
		Mode:    ap.QuotaModeLocalUsage,
		Status:  ap.QuotaStatusUnavailable,
		Windows: []ap.QuotaWindow{},
	}
	if env.UserHome == "" {
		return out
	}
	now := time.Now().UTC()
	if env.Now != nil {
		now = env.Now().UTC()
	}
	root := history.Root(env.UserHome, env.Getenv)
	summary := history.SummarizeUsage(ctx, root, now)
	out.Truncated = summary.Truncated
	if !summary.Available {
		return out
	}
	makeWindow := func(id string, minutes int, b history.UsageBucket) ap.QuotaWindow {
		in, outTok, cr := b.InputTokens, b.OutputTokens, b.CacheReadTokens
		turns, sess := b.Turns, b.Sessions
		return ap.QuotaWindow{
			ID:              id,
			WindowMinutes:   minutes,
			InputTokens:     &in,
			OutputTokens:    &outTok,
			CacheReadTokens: &cr,
			Turns:           &turns,
			Sessions:        &sess,
		}
	}
	out.Status = ap.QuotaStatusAvailable
	out.SampledAt = summary.SampledAt
	out.Windows = []ap.QuotaWindow{
		makeWindow("5h", 300, summary.FiveHour),
		makeWindow("7d", 10080, summary.SevenDay),
	}
	return out
}
