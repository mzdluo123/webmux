package contract

import "time"

// AgentQuotaMode distinguishes exact official quota snapshots from offline
// local rolling-window usage aggregations.
type AgentQuotaMode string

const (
	AgentQuotaModeExactQuota AgentQuotaMode = "exact_quota"
	AgentQuotaModeLocalUsage AgentQuotaMode = "local_usage"
)

// AgentQuotaStatus reports whether local probing found usable data.
type AgentQuotaStatus string

const (
	AgentQuotaStatusAvailable   AgentQuotaStatus = "available"
	AgentQuotaStatusUnavailable AgentQuotaStatus = "unavailable"
)

// AgentQuotaWindow is one rate-limit or rolling-usage window in
// GET /api/agent-quotas. WindowMinutes is 0 when the length is unknown.
type AgentQuotaWindow struct {
	ID               string     `json:"id"`
	Group            string     `json:"group,omitempty"`
	Label            string     `json:"label,omitempty"`
	WindowMinutes    int        `json:"windowMinutes"`
	UsedPercent      *float64   `json:"usedPercent,omitempty"`
	RemainingPercent *float64   `json:"remainingPercent,omitempty"`
	ResetsAt         *time.Time `json:"resetsAt,omitempty"`
	InputTokens      *int64     `json:"inputTokens,omitempty"`
	OutputTokens     *int64     `json:"outputTokens,omitempty"`
	CacheReadTokens  *int64     `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens *int64     `json:"cacheWriteTokens,omitempty"`
	Turns            *int       `json:"turns,omitempty"`
	Sessions         *int       `json:"sessions,omitempty"`
}

// AgentQuotaEntry describes one quota-capable agent in GET /api/agent-quotas.
type AgentQuotaEntry struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Icon      string             `json:"icon"`
	Mode      AgentQuotaMode     `json:"mode"`
	Status    AgentQuotaStatus   `json:"status"`
	SampledAt *time.Time         `json:"sampledAt,omitempty"`
	Truncated bool               `json:"truncated,omitempty"`
	Windows   []AgentQuotaWindow `json:"windows"`
}

// AgentQuotaReport is the response of GET /api/agent-quotas.
type AgentQuotaReport struct {
	CheckedAt time.Time         `json:"checkedAt"`
	Agents    []AgentQuotaEntry `json:"agents"`
}
