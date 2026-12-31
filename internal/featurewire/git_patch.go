package featurewire

import (
	"encoding/base64"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/workspace"
)

func GitChangeSelection(req contract.GitChangeSelection) workspace.ChangeSelection {
	return workspace.ChangeSelection{
		Identities:     each(req.Identities, gitStageIdentityRequest),
		HunkIDs:        req.HunkIDs,
		LineSelections: each(req.LineSelections, gitLineSelectionRequest),
	}
}

func gitPatchFile(f workspace.PatchFile) contract.GitPatchFile { return contract.GitPatchFile(f) }

func GitPatchExport(p workspace.PatchExport) contract.GitPatchExport {
	return contract.GitPatchExport{
		FileName:    p.FileName,
		SHA256:      p.SHA256,
		SizeBytes:   len(p.Patch),
		PatchBase64: base64.StdEncoding.EncodeToString(p.Patch),
		Files:       each(p.Files, gitPatchFile),
		Warnings:    Issues(p.Warnings),
	}
}

func gitShelfEntry(e workspace.ShelfEntry) contract.GitShelfEntry { return contract.GitShelfEntry(e) }

func optionalShelfEntry(e *workspace.ShelfEntry) *contract.GitShelfEntry {
	if e == nil {
		return nil
	}
	out := gitShelfEntry(*e)
	return &out
}

func GitShelfList(l workspace.ShelfList) contract.GitShelfList {
	return contract.GitShelfList{Entries: each(l.Entries, gitShelfEntry), TotalCount: l.TotalCount, MaxCount: l.MaxCount}
}

func GitShelfDetail(d workspace.ShelfDetail) contract.GitShelfDetail {
	return contract.GitShelfDetail{
		Entry:         gitShelfEntry(d.Entry),
		Files:         each(d.Files, gitPatchFile),
		PatchText:     d.PatchText,
		PatchTooLarge: d.PatchTooLarge,
	}
}

func GitPatchPreview(p workspace.PatchPreview, project func(session.Info) contract.SessionInfo) contract.GitPatchPreview {
	return contract.GitPatchPreview{
		ConfirmationID: p.ConfirmationID,
		ExpiresAt:      p.ExpiresAt,
		RepositoryID:   p.RepositoryID,
		WorktreeID:     p.WorktreeID,
		WorktreePath:   p.WorktreePath,
		PatchSHA256:    p.PatchSHA256,
		PatchBytes:     p.PatchBytes,
		Files:          each(p.Files, gitPatchFile),
		StagedPaths:    required(p.StagedPaths),
		UpdateIndex:    p.UpdateIndex,
		Shelf:          optionalShelfEntry(p.Shelf),
		Sessions:       projectedSessions(p.Sessions, project),
		Blockers:       Issues(p.Blockers),
		Warnings:       Issues(p.Warnings),
	}
}

func GitPatchWriteRequest(repositoryID, worktreeID string, req contract.GitPatchWriteRequest) workspace.PatchWriteRequest {
	return workspace.PatchWriteRequest{
		RepositoryID:        repositoryID,
		WorktreeID:          worktreeID,
		ConfirmationID:      req.ConfirmationID,
		ClientRequestID:     req.ClientRequestID,
		PatchSHA256:         req.PatchSHA256,
		AcknowledgeSessions: req.AcknowledgeSessions,
		Name:                req.Name,
		KeepEntry:           req.KeepEntry,
	}
}

func GitPatchWriteResult(r workspace.PatchWriteResult) contract.GitPatchWriteResult {
	return contract.GitPatchWriteResult{
		OperationID: r.OperationID,
		Outcome:     r.Outcome,
		Summary:     r.Summary,
		Shelf:       optionalShelfEntry(r.Shelf),
		Worktree:    Worktree(r.Worktree),
	}
}

func GitChangelists(s workspace.ChangelistSet) contract.GitChangelists {
	return contract.GitChangelists{
		RepositoryID: s.RepositoryID,
		WorktreeID:   s.WorktreeID,
		Revision:     s.Revision,
		Lists: each(s.Lists, func(l workspace.Changelist) contract.GitChangelist {
			return contract.GitChangelist{ID: l.ID, Name: l.Name, Paths: required(l.Paths)}
		}),
	}
}

func GitChangelistInputs(lists []contract.GitChangelistInput) []workspace.Changelist {
	return each(lists, func(l contract.GitChangelistInput) workspace.Changelist { return workspace.Changelist(l) })
}
