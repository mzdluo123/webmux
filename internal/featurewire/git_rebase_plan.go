package featurewire

import (
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/workspace"
)

func GitRebasePlanPreview(p workspace.RebasePlanPreview, project func(session.Info) contract.SessionInfo) contract.GitRebasePlanPreview {
	return contract.GitRebasePlanPreview{
		ConfirmationID: p.ConfirmationID,
		ExpiresAt:      p.ExpiresAt,
		RepositoryID:   p.RepositoryID,
		WorktreeID:     p.WorktreeID,
		WorktreePath:   p.WorktreePath,
		CurrentBranch:  p.CurrentBranch,
		HeadOID:        p.HeadOID,
		BaseOID:        p.BaseOID,
		BaseSubject:    p.BaseSubject,
		Commits: each(p.Commits, func(c workspace.RebasePlanCommit) contract.GitRebasePlanCommit {
			return contract.GitRebasePlanCommit(c)
		}),
		Upstream:     (*contract.GitRebasePlanUpstream)(p.Upstream),
		Push:         PushCheck(p.Push),
		RecoveryHint: p.RecoveryHint,
		Sessions:     projectedSessions(p.Sessions, project),
		Blockers:     Issues(p.Blockers),
		Warnings:     Issues(p.Warnings),
	}
}

func GitRebasePlanSteps(steps []contract.GitRebasePlanStep) []workspace.RebasePlanStep {
	return each(steps, func(s contract.GitRebasePlanStep) workspace.RebasePlanStep { return workspace.RebasePlanStep(s) })
}
