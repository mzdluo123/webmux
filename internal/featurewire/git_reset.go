package featurewire

import (
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/workspace"
)

func GitResetPreview(p workspace.ResetPreview, project func(session.Info) contract.SessionInfo) contract.GitResetPreview {
	out := contract.GitResetPreview{
		ConfirmationID: p.ConfirmationID,
		ExpiresAt:      p.ExpiresAt,
		Kind:           p.Kind,
		Mode:           p.Mode,
		RepositoryID:   p.RepositoryID,
		WorktreeID:     p.WorktreeID,
		WorktreePath:   p.WorktreePath,
		CurrentBranch:  p.CurrentBranch,
		HeadOID:        p.HeadOID,
		HeadSubject:    p.HeadSubject,
		TargetOID:      p.TargetOID,
		TargetSubject:  p.TargetSubject,
		Leaving: contract.GitResetCommitList{
			Total:  p.Leaving.Total,
			Pushed: p.Leaving.Pushed,
			Items:  each(p.Leaving.Items, func(c workspace.ResetCommit) contract.GitResetCommit { return contract.GitResetCommit(c) }),
		},
		Joining:           CommitList(p.Joining),
		Push:              PushCheck(p.Push),
		OtherBranches:     required(p.OtherBranches),
		OtherBranchesMore: p.OtherBranchesMore,
		StagedCount:       p.StagedCount,
		UnstagedCount:     p.UnstagedCount,
		UntrackedCount:    p.UntrackedCount,
		DiscardedPaths:    required(p.DiscardedPaths),
		DiscardedTotal:    p.DiscardedTotal,
		SnapshotPlanned:   p.SnapshotPlanned,
		RecoveryHint:      p.RecoveryHint,
		Sessions:          projectedSessions(p.Sessions, project),
		Blockers:          Issues(p.Blockers),
		Warnings:          Issues(p.Warnings),
	}
	if p.Draft != nil {
		draft := contract.GitUndoDraft(*p.Draft)
		out.Draft = &draft
	}
	return out
}

func GitResetResult(r workspace.ResetResult) contract.GitResetResult {
	return contract.GitResetResult{
		OperationID:       r.OperationID,
		Kind:              r.Kind,
		Mode:              r.Mode,
		Outcome:           r.Outcome,
		Summary:           r.Summary,
		Branch:            r.Branch,
		PreviousHeadOID:   r.PreviousHeadOID,
		HeadOID:           r.HeadOID,
		RecoveryRef:       r.RecoveryRef,
		SnapshotOID:       r.SnapshotOID,
		SnapshotRef:       r.SnapshotRef,
		RecoveryCommand:   r.RecoveryCommand,
		RecoveryExpiresAt: r.RecoveryExpiresAt,
		DraftOutcome:      r.DraftOutcome,
		CommitMessage:     r.CommitMessage,
		ReviewReasons:     required(r.ReviewReasons),
		Worktree:          Worktree(r.Worktree),
	}
}
