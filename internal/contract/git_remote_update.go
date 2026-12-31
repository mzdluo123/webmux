package contract

import "time"

// Git workbench updates of remote branches that discard commits there:
// replacing a diverged upstream with --force-with-lease and deleting a remote
// branch (#552).

// GitForcePushPreviewRequest is the body of
// POST /api/repositories/{id}/git/force-push-preview.
type GitForcePushPreviewRequest struct {
	Branch string `json:"branch"`
}

// GitForcePushPreview answers force-push-preview. ExpectedOID is the upstream
// commit as last fetched and the only one the push replaces. Replaced is null
// when that commit is missing locally: its commits are unknown, not none.
// With blockers ConfirmationID is "" and ExpiresAt is null.
type GitForcePushPreview struct {
	ConfirmationID string        `json:"confirmationId"`
	ExpiresAt      *time.Time    `json:"expiresAt"`
	Branch         string        `json:"branch"`
	Commit         string        `json:"commit"`
	Remote         string        `json:"remote"`
	PushURL        string        `json:"pushUrl"`
	Target         string        `json:"target"`
	ExpectedOID    string        `json:"expectedOid"`
	Replaced       *CommitList   `json:"replaced"`
	Pushing        CommitList    `json:"pushing"`
	Tags           []string      `json:"tags"`
	TagsMore       int           `json:"tagsMore"`
	Protection     string        `json:"protection"` // "" | "default" | "name"
	LastFetchedAt  *time.Time    `json:"lastFetchedAt"`
	Sessions       []SessionInfo `json:"sessions"`
	Blockers       []Issue       `json:"blockers"`
	Warnings       []Issue       `json:"warnings"`
}

// GitForcePushRequest is the body of POST .../git/force-push. BranchName is
// the target's name as typed by the user, required for a protected branch.
type GitForcePushRequest struct {
	ConfirmationID      string `json:"confirmationId"`
	ClientRequestID     string `json:"clientRequestId,omitempty"`
	WorktreeID          string `json:"worktreeId,omitempty"`
	AcknowledgeReplaced bool   `json:"acknowledgeReplaced,omitempty"`
	AcknowledgeUnknown  bool   `json:"acknowledgeUnknown,omitempty"`
	AcknowledgeSessions bool   `json:"acknowledgeSessions,omitempty"`
	BranchName          string `json:"branchName,omitempty"`
}

// GitRemoteBranchDeletePreviewRequest is the body of
// POST /api/repositories/{id}/git/remote-branch-delete-preview. TrackingRef is
// a full refs/remotes/ name.
type GitRemoteBranchDeletePreviewRequest struct {
	TrackingRef string `json:"trackingRef"`
}

// GitRemoteBranchTracker is a local branch whose upstream is the remote branch
// and the worktrees that have it checked out.
type GitRemoteBranchTracker struct {
	Branch        string   `json:"branch"`
	WorktreePaths []string `json:"worktreePaths"`
}

// GitRemoteBranchDeletePreview answers remote-branch-delete-preview. Unmerged
// is null when the remote commit is missing locally.
type GitRemoteBranchDeletePreview struct {
	ConfirmationID string                   `json:"confirmationId"`
	ExpiresAt      *time.Time               `json:"expiresAt"`
	Remote         string                   `json:"remote"`
	PushURL        string                   `json:"pushUrl"`
	Target         string                   `json:"target"`
	TrackingRef    string                   `json:"trackingRef"`
	ExpectedOID    string                   `json:"expectedOid"`
	Unmerged       *CommitList              `json:"unmerged"`
	Trackers       []GitRemoteBranchTracker `json:"trackers"`
	Protection     string                   `json:"protection"` // "" | "default" | "name"
	LastFetchedAt  *time.Time               `json:"lastFetchedAt"`
	Sessions       []SessionInfo            `json:"sessions"`
	Blockers       []Issue                  `json:"blockers"`
	Warnings       []Issue                  `json:"warnings"`
}

// GitRemoteBranchDeleteRequest is the body of POST .../git/remote-branch-delete.
type GitRemoteBranchDeleteRequest struct {
	ConfirmationID      string `json:"confirmationId"`
	ClientRequestID     string `json:"clientRequestId,omitempty"`
	WorktreeID          string `json:"worktreeId,omitempty"`
	AcknowledgeDelete   bool   `json:"acknowledgeDelete,omitempty"`
	AcknowledgeUnmerged bool   `json:"acknowledgeUnmerged,omitempty"`
	AcknowledgeSessions bool   `json:"acknowledgeSessions,omitempty"`
}

// GitRemoteUpdateResult answers force-push and remote-branch-delete, also when
// the remote refused. Outcome is "completed", "remote_moved" (it no longer was
// at PreviousOID), "rejected", "failed" or "uncertain". RemoteOID is where the
// branch was last seen, "" when absent or not read. RecoveryRef is "" and
// RecoveryExpiresAt null when the previous commit was missing locally.
type GitRemoteUpdateResult struct {
	OperationID       string     `json:"operationId"`
	Kind              string     `json:"kind"` // "force_push" | "remote_branch_delete"
	Outcome           string     `json:"outcome"`
	Summary           string     `json:"summary"`
	Remote            string     `json:"remote"`
	Target            string     `json:"target"`
	PreviousOID       string     `json:"previousOid"`
	RemoteOID         string     `json:"remoteOid"`
	RemoteOIDKnown    bool       `json:"remoteOidKnown"`
	RecoveryRef       string     `json:"recoveryRef"`
	RecoveryCommand   string     `json:"recoveryCommand"`
	RecoveryExpiresAt *time.Time `json:"recoveryExpiresAt"`
	Repository        Repository `json:"repository"`
}
