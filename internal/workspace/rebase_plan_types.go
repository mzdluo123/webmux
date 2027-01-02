package workspace

import (
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// What an interactive rebase does with one commit.
const (
	RebasePick   = "pick"
	RebaseReword = "reword"
	RebaseSquash = "squash" // into the kept commit before it, message chosen by the user
	RebaseFixup  = "fixup"  // into the kept commit before it, keeping that one's message
	RebaseDrop   = "drop"
)

const (
	maxRebasePlanCommits      = 100
	maxRebasePlanMessageBytes = 32 << 10
	// rebasePlanTimeout bounds one uninterrupted run of a plan, hooks and
	// signing included.
	rebasePlanTimeout = 10 * time.Minute
)

// RebasePlanCommit is one commit of the range a plan rearranges.
type RebasePlanCommit struct {
	Hash        string
	Subject     string
	Message     string
	AuthorName  string
	AuthorEmail string
	AuthoredAt  string
	Pushed      bool
	Empty       bool // changes no file
	Signed      bool
	// MessageLossy reports bytes that are not valid in the commit's encoding
	// and that Message shows replaced.
	MessageLossy bool
}

// RebasePlanPreviewRequest previews rearranging the commits after BaseOID.
type RebasePlanPreviewRequest struct {
	RepositoryID string
	WorktreeID   string
	BaseOID      string
}

// RebasePlanPreview describes the range before the user plans it. With
// blockers ConfirmationID is empty.
type RebasePlanPreview struct {
	ConfirmationID string
	ExpiresAt      *time.Time
	RepositoryID   string
	WorktreeID     string
	WorktreePath   string
	CurrentBranch  string
	HeadOID        string
	BaseOID        string
	BaseSubject    string
	// Commits runs from the oldest to the newest, the order they apply in.
	Commits []RebasePlanCommit
	// Upstream is nil unless it holds commits of the range.
	Upstream *RebasePlanUpstream
	// Push classifies HEAD, or the newest pushed commit when HEAD is not.
	Push         PushCheck
	RecoveryHint string
	Sessions     []session.Info
	Blockers     []Issue
	Warnings     []Issue
}

// RebasePlanUpstream lets a plan tell whether the branch will diverge from its
// upstream or only fall behind it. The upstream holds the oldest Commits
// commits of the range.
type RebasePlanUpstream struct {
	Name    string
	Commits int
}

// RebasePlanStep is one line of the confirmed plan. Message belongs to the
// commit that starts a group: required for a reword and when a squash follows,
// refused elsewhere.
type RebasePlanStep struct {
	OID     string
	Action  string
	Message string
}

// ExecuteRebasePlanRequest confirms a plan. Steps names every previewed
// commit exactly once.
type ExecuteRebasePlanRequest struct {
	RepositoryID        string
	WorktreeID          string
	ConfirmationID      string
	ClientRequestID     string
	Steps               []RebasePlanStep
	AcknowledgeSessions bool
	AcknowledgePushed   bool
}

// rebasePlanState is what a preview shows and its execution checks again.
type rebasePlanState struct {
	commonDir    string
	worktreePath string
	branch       string
	headOID      string
	baseOID      string
	baseSubject  string
	commits      []planCommit
	push         PushCheck
	upstream     RebasePlanUpstream // zero unless it holds commits of the range
	sessions     []session.Info
	blockers     []Issue
	warnings     []Issue
}

func (st *rebasePlanState) block(code, message string) {
	st.blockers = append(st.blockers, Issue{Code: code, Message: message})
}

func (st *rebasePlanState) warn(code, message string) {
	st.warnings = append(st.warnings, Issue{Code: code, Message: message})
}
