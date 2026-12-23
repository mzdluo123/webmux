package featurewire

import (
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/agentquota"
	"github.com/rainchan/webmux/internal/contract"
)

// AgentQuotaReport converts an agentquota.Report into its wire DTO.
func AgentQuotaReport(r agentquota.Report) contract.AgentQuotaReport {
	return contract.AgentQuotaReport{
		CheckedAt: r.CheckedAt,
		Agents:    each(r.Agents, agentQuotaEntry),
	}
}

func agentQuotaEntry(e agentquota.Entry) contract.AgentQuotaEntry {
	return contract.AgentQuotaEntry{
		ID:        e.ID,
		Title:     e.Title,
		Icon:      e.Icon,
		Mode:      contract.AgentQuotaMode(e.Mode),
		Status:    contract.AgentQuotaStatus(e.Status),
		SampledAt: e.SampledAt,
		Truncated: e.Truncated,
		Windows:   each(e.Windows, agentQuotaWindow),
	}
}

func agentQuotaWindow(w agentprofile.QuotaWindow) contract.AgentQuotaWindow {
	return contract.AgentQuotaWindow{
		ID:               w.ID,
		Group:            w.Group,
		Label:            w.Label,
		WindowMinutes:    w.WindowMinutes,
		UsedPercent:      w.UsedPercent,
		RemainingPercent: w.RemainingPercent,
		ResetsAt:         w.ResetsAt,
		InputTokens:      w.InputTokens,
		OutputTokens:     w.OutputTokens,
		CacheReadTokens:  w.CacheReadTokens,
		CacheWriteTokens: w.CacheWriteTokens,
		Turns:            w.Turns,
		Sessions:         w.Sessions,
	}
}
