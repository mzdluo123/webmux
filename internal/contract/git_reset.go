package contract

import "time"

// Git workbench history rewriting: undoing the last commit and resetting the
// checked-out branch (#552).

// GitUndoCommitPreviewRequest is the empty JSON body of
// POST /api/repositories/{id}/worktrees/{worktreeId}/git/undo-commit-preview.
type GitUndoCommitPreviewRequest struct{}

// GitResetPreviewRequest is the body of POST .../git/reset-preview.
type GitResetPreviewRequest struct {
	TargetOID string `json:"targetOid"`
	Mode      string `json:"mode"` // "soft" | "mixed" | "hard"
}

// GitResetCommit is one commit leaving the branch.
type GitResetCommit struct {
	Hash        string `json:"hash"`
	Subject     string `json:"subject"`
	Author      string `json:"author"`
	CommittedAt string `json:"committedAt"`
	Pushed      bool   `json:"pushed"`
}

// GitResetCommitList holds the newest leaving commits and the counts of all.
type GitResetCommitList struct {
	Total  int              `json:"total"`
	Pushed int              `json:"pushed"`
	Items  []GitResetCommit `json:"items"`
}

// GitUndoDraft pairs the undone commit's message with the stored draft.
type GitUndoDraft struct {
	State          string `json:"state"` // "empty" | "same" | "conflict" | "unavailable"
	Message        string `json:"message"`
	CurrentSubject string `json:"currentSubject"`
	CurrentBody    string `json:"currentBody"`
}

// GitResetPreview answers undo-commit-preview and reset-preview. With blockers
// ConfirmationID is "" and ExpiresAt is null. Draft is null for a reset.
type GitResetPreview struct {
	ConfirmationID    string             `json:"confirmationId"`
	ExpiresAt         *time.Time         `json:"expiresAt"`
	Kind              string             `json:"kind"` // "undo_commit" | "reset"
	Mode              string             `json:"mode"`
	RepositoryID      string             `json:"repositoryId"`
	WorktreeID        string             `json:"worktreeId"`
	WorktreePath      string             `json:"worktreePath"`
	CurrentBranch     string             `json:"currentBranch"`
	HeadOID           string             `json:"headOid"`
	HeadSubject       string             `json:"headSubject"`
	TargetOID         string             `json:"targetOid"`
	TargetSubject     string             `json:"targetSubject"`
	Leaving           GitResetCommitList `json:"leaving"`
	Joining           CommitList         `json:"joining"`
	Push              PushCheck          `json:"push"`
	OtherBranches     []string           `json:"otherBranches"`
	OtherBranchesMore int                `json:"otherBranchesMore"`
	StagedCount       int                `json:"stagedCount"`
	UnstagedCount     int                `json:"unstagedCount"`
	UntrackedCount    int                `json:"untrackedCount"`
	DiscardedPaths    []string           `json:"discardedPaths"`
	DiscardedTotal    int                `json:"discardedTotal"`
	SnapshotPlanned   bool               `json:"snapshotPlanned"`
	RecoveryHint      string             `json:"recoveryHint"`
	Draft             *GitUndoDraft      `json:"draft"`
	Sessions          []SessionInfo      `json:"sessions"`
	Blockers          []Issue            `json:"blockers"`
	Warnings          []Issue            `json:"warnings"`
}

// GitUndoCommitRequest is the body of POST .../git/undo-commit. DraftAction is
// "keep", "replace" or "merge" and required for a conflicting draft.
type GitUndoCommitRequest struct {
	ConfirmationID      string `json:"confirmationId"`
	ClientRequestID     string `json:"clientRequestId,omitempty"`
	AcknowledgeSessions bool   `json:"acknowledgeSessions,omitempty"`
	AcknowledgePushed   bool   `json:"acknowledgePushed,omitempty"`
	DraftAction         string `json:"draftAction,omitempty"`
}

// GitResetRequest is the body of POST .../git/reset.
type GitResetRequest struct {
	ConfirmationID      string `json:"confirmationId"`
	ClientRequestID     string `json:"clientRequestId,omitempty"`
	AcknowledgeSessions bool   `json:"acknowledgeSessions,omitempty"`
	AcknowledgePushed   bool   `json:"acknowledgePushed,omitempty"`
	AcknowledgeHard     bool   `json:"acknowledgeHard,omitempty"`
}

// GitResetResult answers undo-commit and reset.
type GitResetResult struct {
	OperationID       string    `json:"operationId"`
	Kind              string    `json:"kind"`
	Mode              string    `json:"mode"`
	Outcome           string    `json:"outcome"` // "completed" | "needs_review"
	Summary           string    `json:"summary"`
	Branch            string    `json:"branch"`
	PreviousHeadOID   string    `json:"previousHeadOid"`
	HeadOID           string    `json:"headOid"`
	RecoveryRef       string    `json:"recoveryRef"`
	SnapshotOID       string    `json:"snapshotOid,omitempty"`
	SnapshotRef       string    `json:"snapshotRef,omitempty"`
	RecoveryCommand   string    `json:"recoveryCommand"`
	RecoveryExpiresAt time.Time `json:"recoveryExpiresAt"`
	DraftOutcome      string    `json:"draftOutcome,omitempty"`
	CommitMessage     string    `json:"commitMessage,omitempty"`
	ReviewReasons     []string  `json:"reviewReasons"`
	Worktree          Worktree  `json:"worktree"`
}
