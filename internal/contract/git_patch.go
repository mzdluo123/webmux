package contract

import "time"

// Git patch export and import, shelf and changelist shapes (#552).

// GitChangeSelection names changes by the snapshot identities the client saw:
// whole files, or hunks or lines of exactly one file. It is the body of
// POST /api/repositories/{id}/worktrees/{worktreeId}/git/patch-export and
// POST .../git/shelf-preview.
type GitChangeSelection struct {
	Identities     []GitStageFileIdentity `json:"identities"`
	HunkIDs        []string               `json:"hunkIds,omitempty"`
	LineSelections []GitLineSelection     `json:"lineSelections,omitempty"`
}

// GitPatchFile is one path a patch changes. Modes are Git modes, empty for a
// missing side.
type GitPatchFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	OldMode   string `json:"oldMode,omitempty"`
	NewMode   string `json:"newMode,omitempty"`
	Binary    bool   `json:"binary"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// GitPatchExport answers POST .../git/patch-export and
// GET /api/repositories/{id}/git/shelves/{shelfId}/patch. Patches may hold any
// bytes, so the content is base64.
type GitPatchExport struct {
	FileName    string         `json:"fileName"`
	SHA256      string         `json:"sha256"`
	SizeBytes   int            `json:"sizeBytes"`
	PatchBase64 string         `json:"patchBase64"`
	Files       []GitPatchFile `json:"files"`
	Warnings    []Issue        `json:"warnings"`
}

// GitShelfEntry summarizes one shelf entry. State is "pending" while its
// changes may still be in the worktree, otherwise "complete".
type GitShelfEntry struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	State        string    `json:"state"`
	WorktreeID   string    `json:"worktreeId"`
	WorktreePath string    `json:"worktreePath"`
	Branch       string    `json:"branch,omitempty"`
	HeadOID      string    `json:"headOid,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	PatchSHA256  string    `json:"patchSha256"`
	PatchBytes   int       `json:"patchBytes"`
	FileCount    int       `json:"fileCount"`
	Additions    int       `json:"additions"`
	Deletions    int       `json:"deletions"`
}

// GitShelfList answers GET /api/repositories/{id}/git/shelves. The counts
// cover every repository, which share one capacity.
type GitShelfList struct {
	Entries    []GitShelfEntry `json:"entries"`
	TotalCount int             `json:"totalCount"`
	MaxCount   int             `json:"maxCount"`
}

// GitShelfDetail answers GET .../git/shelves/{shelfId}. PatchText replaces
// invalid UTF-8 and is empty when patchTooLarge is set; the patch endpoint
// returns the exact bytes.
type GitShelfDetail struct {
	Entry         GitShelfEntry  `json:"entry"`
	Files         []GitPatchFile `json:"files"`
	PatchText     string         `json:"patchText"`
	PatchTooLarge bool           `json:"patchTooLarge"`
}

// GitShelfDeleteRequest is the body of POST .../git/shelves/{shelfId}/delete.
type GitShelfDeleteRequest struct {
	PatchSHA256     string `json:"patchSha256"`
	ClientRequestID string `json:"clientRequestId,omitempty"`
}

// GitShelfDeleteResult answers POST .../git/shelves/{shelfId}/delete.
type GitShelfDeleteResult struct {
	OperationID string `json:"operationId"`
	ShelfID     string `json:"shelfId"`
	Summary     string `json:"summary"`
}

// GitShelfApplyPreviewRequest is the body of
// POST /api/repositories/{id}/worktrees/{worktreeId}/git/shelf-apply-preview.
type GitShelfApplyPreviewRequest struct {
	ShelfID string `json:"shelfId"`
}

// GitPatchPreviewRequest is the body of POST .../git/patch-preview.
type GitPatchPreviewRequest struct {
	PatchBase64 string `json:"patchBase64"`
	UpdateIndex bool   `json:"updateIndex,omitempty"`
}

// GitPatchPreview answers the shelf-preview, shelf-apply-preview and
// patch-preview endpoints. Without a confirmationId the blockers refuse it.
type GitPatchPreview struct {
	ConfirmationID string         `json:"confirmationId"`
	ExpiresAt      *time.Time     `json:"expiresAt"`
	RepositoryID   string         `json:"repositoryId"`
	WorktreeID     string         `json:"worktreeId"`
	WorktreePath   string         `json:"worktreePath"`
	PatchSHA256    string         `json:"patchSha256"`
	PatchBytes     int            `json:"patchBytes"`
	Files          []GitPatchFile `json:"files"`
	StagedPaths    []string       `json:"stagedPaths"`
	UpdateIndex    bool           `json:"updateIndex"`
	Shelf          *GitShelfEntry `json:"shelf"`
	Sessions       []SessionInfo  `json:"sessions"`
	Blockers       []Issue        `json:"blockers"`
	Warnings       []Issue        `json:"warnings"`
}

// GitPatchWriteRequest is the body of POST .../git/shelf, .../git/shelf-apply
// and .../git/patch-apply. Name belongs to shelf, keepEntry to shelf-apply.
type GitPatchWriteRequest struct {
	ConfirmationID      string `json:"confirmationId"`
	PatchSHA256         string `json:"patchSha256"`
	ClientRequestID     string `json:"clientRequestId,omitempty"`
	AcknowledgeSessions bool   `json:"acknowledgeSessions,omitempty"`
	Name                string `json:"name,omitempty"`
	KeepEntry           bool   `json:"keepEntry,omitempty"`
}

// GitPatchWriteResult answers the three write endpoints. Shelf is null for an
// imported patch and once the entry was removed.
type GitPatchWriteResult struct {
	OperationID string         `json:"operationId"`
	Outcome     string         `json:"outcome"`
	Summary     string         `json:"summary"`
	Shelf       *GitShelfEntry `json:"shelf"`
	Worktree    Worktree       `json:"worktree"`
}

// GitChangelist is a named group of paths.
type GitChangelist struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// GitChangelists answers GET and PUT .../git/changelists. Git never reads the
// grouping and commits ignore it.
type GitChangelists struct {
	RepositoryID string          `json:"repositoryId"`
	WorktreeID   string          `json:"worktreeId"`
	Revision     int             `json:"revision"`
	Lists        []GitChangelist `json:"lists"`
}

// GitChangelistInput is one list of a replacement; an empty ID creates it.
type GitChangelistInput struct {
	ID    string   `json:"id,omitempty"`
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// GitChangelistsRequest is the body of PUT .../git/changelists. It replaces
// the whole grouping when baseRevision is still current.
type GitChangelistsRequest struct {
	BaseRevision int                  `json:"baseRevision"`
	Lists        []GitChangelistInput `json:"lists"`
}
