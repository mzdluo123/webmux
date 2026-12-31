package workspace

import (
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// Reset modes, as in git reset.
const (
	ResetSoft  = "soft"
	ResetMixed = "mixed"
	ResetHard  = "hard"
)

const (
	ResetOutcomeCompleted   = "completed"
	ResetOutcomeNeedsReview = "needs_review"
)

// How the worktree's stored commit draft relates to the undone commit's
// message.
const (
	UndoDraftEmpty       = "empty"
	UndoDraftSame        = "same"
	UndoDraftConflict    = "conflict"
	UndoDraftUnavailable = "unavailable"
)

// What to do with a different, non-empty draft.
const (
	DraftActionKeep    = "keep"
	DraftActionReplace = "replace"
	DraftActionMerge   = "merge"
)

// What happened to the draft. Unknown means the service restarted before it
// recorded the outcome.
const (
	DraftOutcomeRestored = "restored"
	DraftOutcomeReplaced = "replaced"
	DraftOutcomeMerged   = "merged"
	DraftOutcomeKept     = "kept"
	DraftOutcomeFailed   = "failed"
	DraftOutcomeUnknown  = "unknown"
)

// maxResetListedPaths bounds the paths a reset preview lists.
const maxResetListedPaths = 100

// ResetCommit is one commit leaving the branch; Pushed reports whether a
// remote-tracking ref contains it.
type ResetCommit struct {
	Hash        string
	Subject     string
	Author      string
	CommittedAt string
	Pushed      bool
}

// ResetCommitList is the newest commits leaving the branch, how many leave in
// total and how many of those are pushed.
type ResetCommitList struct {
	Total  int
	Pushed int
	Items  []ResetCommit
}

// UndoDraftPreview pairs the undone commit's message with the stored draft.
type UndoDraftPreview struct {
	State          string
	Message        string
	CurrentSubject string
	CurrentBody    string
}

// UndoCommitPreviewRequest previews undoing the checked-out branch's last
// commit.
type UndoCommitPreviewRequest struct {
	RepositoryID string
	WorktreeID   string
}

// ResetPreviewRequest previews moving the checked-out branch to TargetOID.
type ResetPreviewRequest struct {
	RepositoryID string
	WorktreeID   string
	TargetOID    string
	Mode         string
}

// ResetPreview describes a reset, or an undo of the last commit, before
// anything changes. With blockers ConfirmationID is empty.
type ResetPreview struct {
	ConfirmationID string
	ExpiresAt      *time.Time
	Kind           string // GitOpUndoCommit | GitOpReset
	Mode           string
	RepositoryID   string
	WorktreeID     string
	WorktreePath   string
	CurrentBranch  string
	HeadOID        string
	HeadSubject    string
	TargetOID      string
	TargetSubject  string
	// Leaving are the commits only the old position reaches, Joining those
	// only the target reaches.
	Leaving ResetCommitList
	Joining CommitList
	// Push classifies the newest pushed commit that leaves, or HEAD when
	// none does.
	Push              PushCheck
	OtherBranches     []string
	OtherBranchesMore int
	StagedCount       int
	UnstagedCount     int
	UntrackedCount    int
	// DiscardedPaths are the tracked paths whose uncommitted changes a hard
	// reset removes from the working tree.
	DiscardedPaths []string
	DiscardedTotal int
	// SnapshotPlanned reports that execution saves the uncommitted changes
	// it replaces, and refuses to continue when it cannot.
	SnapshotPlanned bool
	RecoveryHint    string
	Draft           *UndoDraftPreview
	Sessions        []session.Info
	Blockers        []Issue
	Warnings        []Issue
}

// ExecuteUndoCommitRequest confirms an undo preview. DraftAction is required
// when the preview reported a conflicting draft.
type ExecuteUndoCommitRequest struct {
	RepositoryID        string
	WorktreeID          string
	ConfirmationID      string
	ClientRequestID     string
	AcknowledgeSessions bool
	AcknowledgePushed   bool
	DraftAction         string
}

// ExecuteResetRequest confirms a reset preview. AcknowledgeHard is required
// for hard resets.
type ExecuteResetRequest struct {
	RepositoryID        string
	WorktreeID          string
	ConfirmationID      string
	ClientRequestID     string
	AcknowledgeSessions bool
	AcknowledgePushed   bool
	AcknowledgeHard     bool
}

// ResetResult is the outcome of a reset or undo. RecoveryRef keeps the
// previous HEAD commit and SnapshotRef, when present, the replaced
// uncommitted changes, both at least until RecoveryExpiresAt.
type ResetResult struct {
	OperationID       string
	Kind              string
	Mode              string
	Outcome           string
	Summary           string
	Branch            string
	PreviousHeadOID   string
	HeadOID           string
	RecoveryRef       string
	SnapshotOID       string
	SnapshotRef       string
	RecoveryCommand   string
	RecoveryExpiresAt time.Time
	// DraftOutcome and CommitMessage are set for an undo.
	DraftOutcome  string
	CommitMessage string
	ReviewReasons []string
	Worktree      Worktree
}

// resetState is what a preview shows and its execution checks again.
type resetState struct {
	kind              string
	mode              string
	commonDir         string
	worktreePath      string
	branch            string
	headOID           string
	headSubject       string
	targetOID         string
	targetSubject     string
	leaving           ResetCommitList
	joining           CommitList
	push              PushCheck
	upstream          resetUpstream
	otherBranches     []string
	otherBranchesMore int
	stagedCount       int
	unstagedCount     int
	untrackedCount    int
	discardedPaths    []string
	content           resetContent
	draft             *undoDraftState
	sessions          []session.Info
	blockers          []Issue
	warnings          []Issue
}

// resetUpstream tells how the branch relates to its upstream once moved. name is
// "" unless the upstream holds commits that leave the branch.
type resetUpstream struct {
	name     string
	diverges bool
}

// resetContent fingerprints the uncommitted state. Neither digest depends on
// HEAD, so both stay comparable after the branch moved.
type resetContent struct {
	indexDigest string
	indexTree   string
	// worktreeDigest covers tracked files that differ from the index.
	worktreeDigest string
	// snapshotStaged and snapshotUnstaged count the changes a snapshot can
	// and must hold. Submodule checkouts are left alone by a reset.
	snapshotStaged   int
	snapshotUnstaged int
}

type undoDraftState struct {
	state   string
	message string
	stored  CommitDraft
}

// needsSnapshot reports whether the reset replaces uncommitted content.
func (st *resetState) needsSnapshot() bool {
	switch st.mode {
	case ResetMixed:
		return st.content.snapshotStaged > 0
	case ResetHard:
		return st.content.snapshotStaged+st.content.snapshotUnstaged > 0
	default:
		return false
	}
}

// pushedRisk reports whether rewriting may diverge from a remote. An unknown
// push state counts as pushed.
func (st *resetState) pushedRisk() bool {
	return st.leaving.Pushed > 0 || (st.leaving.Total > 0 && st.push.State == PushUnknown)
}
