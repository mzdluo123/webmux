package featurewire

import (
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/workspace"
)

func GitForcePushPreview(p workspace.ForcePushPreview, project func(session.Info) contract.SessionInfo) contract.GitForcePushPreview {
	return contract.GitForcePushPreview{
		ConfirmationID: p.ConfirmationID, ExpiresAt: p.ExpiresAt, Branch: p.Branch, Commit: p.Commit,
		Remote: p.Remote, PushURL: p.PushURL, Target: p.Target, ExpectedOID: p.ExpectedOID,
		Replaced: knownCommitList(p.Replaced), Pushing: CommitList(p.Pushing), Tags: required(p.Tags), TagsMore: p.TagsMore,
		Protection: p.Protection, LastFetchedAt: p.LastFetchedAt,
		Sessions: projectedSessions(p.Sessions, project), Blockers: Issues(p.Blockers), Warnings: Issues(p.Warnings),
	}
}

func GitRemoteBranchDeletePreview(p workspace.RemoteBranchDeletePreview, project func(session.Info) contract.SessionInfo) contract.GitRemoteBranchDeletePreview {
	return contract.GitRemoteBranchDeletePreview{
		ConfirmationID: p.ConfirmationID, ExpiresAt: p.ExpiresAt,
		Remote: p.Remote, PushURL: p.PushURL, Target: p.Target, TrackingRef: p.TrackingRef, ExpectedOID: p.ExpectedOID,
		Unmerged: knownCommitList(p.Unmerged),
		Trackers: each(p.Trackers, func(t workspace.RemoteBranchTracker) contract.GitRemoteBranchTracker {
			return contract.GitRemoteBranchTracker{Branch: t.Branch, WorktreePaths: required(t.WorktreePaths)}
		}),
		Protection: p.Protection, LastFetchedAt: p.LastFetchedAt,
		Sessions: projectedSessions(p.Sessions, project), Blockers: Issues(p.Blockers), Warnings: Issues(p.Warnings),
	}
}

func GitRemoteUpdateResult(r workspace.RemoteUpdateResult) contract.GitRemoteUpdateResult {
	return contract.GitRemoteUpdateResult{
		OperationID: r.OperationID, Kind: r.Kind, Outcome: r.Outcome, Summary: r.Summary, Remote: r.Remote, Target: r.Target,
		PreviousOID: r.PreviousOID, RemoteOID: r.RemoteOID, RemoteOIDKnown: r.RemoteOIDKnown,
		RecoveryRef: r.RecoveryRef, RecoveryCommand: r.RecoveryCommand, RecoveryExpiresAt: r.RecoveryExpiresAt,
		Repository: Repository(r.Repository),
	}
}

// knownCommitList keeps an unknown list apart from an empty one.
func knownCommitList(l *workspace.CommitList) *contract.CommitList {
	if l == nil {
		return nil
	}
	out := CommitList(*l)
	return &out
}
