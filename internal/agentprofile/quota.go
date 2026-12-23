package agentprofile

import (
	"context"
	"time"
)

// QuotaMode distinguishes official rate-limit snapshots from local usage
// aggregations derived from on-disk conversation logs.
type QuotaMode string

const (
	QuotaModeExactQuota QuotaMode = "exact_quota"
	QuotaModeLocalUsage QuotaMode = "local_usage"
)

// QuotaStatus reports whether offline probing found usable local data.
type QuotaStatus string

const (
	QuotaStatusAvailable   QuotaStatus = "available"
	QuotaStatusUnavailable QuotaStatus = "unavailable"
)

// QuotaEnv supplies read-only environment context to an offline quota probe.
type QuotaEnv struct {
	UserHome string
	Getenv   func(string) string
	Now      func() time.Time
}

// QuotaWindow is one rate-limit or rolling-usage window. Group and Label are
// set by agents that track several accounts or limits of the same length: Group
// names the account the window belongs to and Label the limit. WindowMinutes is
// 0 when the provider does not state a length; such a window has a Label.
type QuotaWindow struct {
	ID               string
	Group            string
	Label            string
	WindowMinutes    int
	UsedPercent      *float64
	RemainingPercent *float64
	ResetsAt         *time.Time
	InputTokens      *int64
	OutputTokens     *int64
	CacheReadTokens  *int64
	CacheWriteTokens *int64
	Turns            *int
	Sessions         *int
}

// QuotaSnapshot is one adapter's offline probe outcome.
type QuotaSnapshot struct {
	Mode      QuotaMode
	Status    QuotaStatus
	SampledAt *time.Time
	Truncated bool
	Windows   []QuotaWindow
}

// QuotaProbe is an optional Agent interface for offline, read-only local quota
// or rolling-window usage inspection. Implementations never perform outbound
// network requests, follow symlinks, or expose message text, paths, or secrets.
type QuotaProbe interface {
	ProbeQuota(ctx context.Context, env QuotaEnv) QuotaSnapshot
}
