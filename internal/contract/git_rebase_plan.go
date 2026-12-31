package contract

import "time"

// Git workbench interactive rebase (#552). Executing a plan answers with a
// GitDivergenceResult, as continuing or aborting it does.

// GitRebasePlanPreviewRequest is the body of
// POST /api/repositories/{id}/worktrees/{worktreeId}/git/rebase-plan-preview.
type GitRebasePlanPreviewRequest struct {
	BaseOID string `json:"baseOid"`
}

// GitRebasePlanCommit is one commit after the base.
type GitRebasePlanCommit struct {
	Hash         string `json:"hash"`
	Subject      string `json:"subject"`
	Message      string `json:"message"`
	AuthorName   string `json:"authorName"`
	AuthorEmail  string `json:"authorEmail"`
	AuthoredAt   string `json:"authoredAt"`
	Pushed       bool   `json:"pushed"`
	Empty        bool   `json:"empty"`
	Signed       bool   `json:"signed"`
	MessageLossy bool   `json:"messageLossy"`
}

// GitRebasePlanPreview answers rebase-plan-preview; Commits runs from the
// oldest to the newest. With blockers ConfirmationID is "" and ExpiresAt is
// null.
type GitRebasePlanPreview struct {
	ConfirmationID string                `json:"confirmationId"`
	ExpiresAt      *time.Time            `json:"expiresAt"`
	RepositoryID   string                `json:"repositoryId"`
	WorktreeID     string                `json:"worktreeId"`
	WorktreePath   string                `json:"worktreePath"`
	CurrentBranch  string                `json:"currentBranch"`
	HeadOID        string                `json:"headOid"`
	BaseOID        string                `json:"baseOid"`
	BaseSubject    string                `json:"baseSubject"`
	Commits        []GitRebasePlanCommit `json:"commits"`
	// Upstream is omitted unless it holds commits of the range.
	Upstream     *GitRebasePlanUpstream `json:"upstream,omitempty"`
	Push         PushCheck              `json:"push"`
	RecoveryHint string                 `json:"recoveryHint"`
	Sessions     []SessionInfo          `json:"sessions"`
	Blockers     []Issue                `json:"blockers"`
	Warnings     []Issue                `json:"warnings"`
}

// GitRebasePlanUpstream says that the branch's upstream holds the oldest Commits
// commits of the range. A plan that changes one of them makes the branch
// diverge, or only fall behind when it just drops the newest commits.
type GitRebasePlanUpstream struct {
	Name    string `json:"name"`
	Commits int    `json:"commits"`
}

// GitRebasePlanStep is one line of a plan. Message is the new message of the
// resulting commit and belongs to the pick or reword that starts it: required
// for a reword and when a squash follows, refused elsewhere.
type GitRebasePlanStep struct {
	OID     string `json:"oid"`
	Action  string `json:"action"` // "pick" | "reword" | "squash" | "fixup" | "drop"
	Message string `json:"message,omitempty"`
}

// GitRebasePlanRequest is the body of POST .../git/rebase-plan. Steps names
// every previewed commit exactly once, in the order to apply.
type GitRebasePlanRequest struct {
	ConfirmationID      string              `json:"confirmationId"`
	ClientRequestID     string              `json:"clientRequestId,omitempty"`
	Steps               []GitRebasePlanStep `json:"steps"`
	AcknowledgeSessions bool                `json:"acknowledgeSessions,omitempty"`
	AcknowledgePushed   bool                `json:"acknowledgePushed,omitempty"`
}
