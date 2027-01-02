package workspace

import (
	"context"
	"slices"
	"strings"
	"time"
)

// maxShelfPatchText bounds the patch text returned for reading; larger
// patches are only available as a download.
const maxShelfPatchText = 1 << 20

// ShelfEntry summarizes one shelf entry without its content.
type ShelfEntry struct {
	ID           string
	Name         string
	State        string
	WorktreeID   string
	WorktreePath string
	Branch       string
	HeadOID      string
	CreatedAt    time.Time
	PatchSHA256  string
	PatchBytes   int
	FileCount    int
	Additions    int
	Deletions    int
}

// ShelfList is every entry of a repository, newest first, with the shared
// capacity.
type ShelfList struct {
	Entries    []ShelfEntry
	TotalCount int
	MaxCount   int
}

// ShelfDetail is one entry with its files. PatchText is empty and
// PatchTooLarge set when the patch is too large to read inline.
type ShelfDetail struct {
	Entry         ShelfEntry
	Files         []PatchFile
	PatchText     string
	PatchTooLarge bool
}

// ShelfDeleteRequest deletes an entry for good. PatchSHA256 must repeat the
// digest the client showed.
type ShelfDeleteRequest struct {
	RepositoryID    string
	ShelfID         string
	PatchSHA256     string
	ClientRequestID string
}

// ShelfDeleteResult reports a deleted entry.
type ShelfDeleteResult struct {
	OperationID string
	ShelfID     string
	Summary     string
}

func shelfEntry(r shelfRecord) *ShelfEntry {
	entry := &ShelfEntry{
		ID: r.ID, Name: r.Name, State: r.State, WorktreeID: r.WorktreeID, WorktreePath: r.WorktreePath,
		Branch: r.Branch, HeadOID: r.HeadOID, CreatedAt: r.CreatedAt, PatchSHA256: r.PatchSHA256,
		PatchBytes: len(r.Patch)/4*3 - strings.Count(r.Patch[max(0, len(r.Patch)-2):], "="),
		FileCount:  len(r.Files),
	}
	for _, file := range r.Files {
		entry.Additions += file.Additions
		entry.Deletions += file.Deletions
	}
	return entry
}

func shelfPatchFiles(r shelfRecord) []PatchFile {
	files := make([]PatchFile, 0, len(r.Files))
	for _, file := range r.Files {
		files = append(files, PatchFile{
			Path: file.Path, Status: file.Status, OldMode: file.OldMode, NewMode: file.NewMode,
			Binary: file.Binary, Additions: file.Additions, Deletions: file.Deletions,
		})
	}
	return files
}

// ListShelves lists the entries created in any worktree of the repository.
// Entries survive removing the worktree or unregistering the repository.
func (s *Service) ListShelves(ctx context.Context, repositoryID string) (ShelfList, error) {
	loc, err := s.LocateRepository(ctx, repositoryID)
	if err != nil {
		return ShelfList{}, err
	}
	records, err := s.shelfRecords()
	if err != nil {
		return ShelfList{}, err
	}
	list := ShelfList{Entries: []ShelfEntry{}, TotalCount: len(records), MaxCount: MaxShelfEntries}
	for _, record := range records {
		if record.CommonDir == loc.CommonDir {
			list.Entries = append(list.Entries, *shelfEntry(record))
		}
	}
	slices.SortStableFunc(list.Entries, func(a, b ShelfEntry) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return list, nil
}

func (s *Service) locateShelf(ctx context.Context, repositoryID, shelfID string) (shelfRecord, []byte, error) {
	loc, err := s.LocateRepository(ctx, repositoryID)
	if err != nil {
		return shelfRecord{}, nil, err
	}
	record, err := s.shelfRecord(loc.CommonDir, shelfID)
	if err != nil {
		return shelfRecord{}, nil, err
	}
	patch, err := record.patchBytes()
	return record, patch, err
}

// GetShelf returns one entry with its readable patch text.
func (s *Service) GetShelf(ctx context.Context, repositoryID, shelfID string) (ShelfDetail, error) {
	record, patch, err := s.locateShelf(ctx, repositoryID, shelfID)
	if err != nil {
		return ShelfDetail{}, err
	}
	detail := ShelfDetail{Entry: *shelfEntry(record), Files: shelfPatchFiles(record)}
	if len(patch) > maxShelfPatchText {
		detail.PatchTooLarge = true
	} else {
		detail.PatchText = strings.ToValidUTF8(string(patch), "\uFFFD")
	}
	return detail, nil
}

// ExportShelf returns an entry's patch as a download.
func (s *Service) ExportShelf(ctx context.Context, repositoryID, shelfID string) (PatchExport, error) {
	record, patch, err := s.locateShelf(ctx, repositoryID, shelfID)
	if err != nil {
		return PatchExport{}, err
	}
	return PatchExport{
		FileName: patchFileName(record.Name, record.CreatedAt.Local()),
		SHA256:   record.PatchSHA256,
		Patch:    patch,
		Files:    shelfPatchFiles(record),
		Warnings: []Issue{},
	}, nil
}

// DeleteShelf removes an entry without applying it. It waits for a running
// write of the repository, so an entry being taken back is not deleted.
func (s *Service) DeleteShelf(ctx context.Context, req ShelfDeleteRequest) (ShelfDeleteResult, error) {
	reqHash := hashOperationRequest(GitOpShelfDelete, req.RepositoryID, req.ShelfID, req.PatchSHA256)
	return runIdempotentOperation(ctx, s, req.RepositoryID, req.ClientRequestID, GitOpShelfDelete, reqHash,
		func(op GitOperation) (ShelfDeleteResult, error) {
			switch op.Status {
			case GitOpSucceeded:
				return ShelfDeleteResult{OperationID: op.ID, ShelfID: op.Preview.Target, Summary: op.Summary}, nil
			case GitOpFailed:
				return ShelfDeleteResult{}, replayFailureError(op)
			}
			return ShelfDeleteResult{}, problemf(ErrUncertain, "%s", op.Summary)
		},
		func(opID string) (ShelfDeleteResult, error) { return s.deleteShelfOnce(ctx, req, opID, reqHash) },
	)
}

func (s *Service) deleteShelfOnce(ctx context.Context, req ShelfDeleteRequest, opID, reqHash string) (ShelfDeleteResult, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	r, err := s.repository(req.RepositoryID)
	if err != nil {
		return ShelfDeleteResult{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return ShelfDeleteResult{}, err
	}
	defer release(r)
	record, err := s.shelfRecord(r.entry.CommonDir, req.ShelfID)
	if err != nil {
		return ShelfDeleteResult{}, err
	}
	if record.PatchSHA256 != req.PatchSHA256 {
		return ShelfDeleteResult{}, problemf(ErrStale, "搁置条目已变化，请刷新后重试")
	}
	summary := "已删除搁置「" + record.Name + "」"
	if err := s.recordOperationStart(GitOperation{
		ID: opID, RepositoryID: req.RepositoryID, ClientRequestID: req.ClientRequestID, RequestHash: reqHash,
		Kind: GitOpShelfDelete, Status: GitOpRunning, StartedAt: time.Now().UTC(),
		Summary: "正在删除搁置「" + record.Name + "」",
		Preview: GitOperationPreview{Target: record.ID, WorktreePath: record.WorktreePath},
	}); err != nil {
		return ShelfDeleteResult{}, err
	}
	if err := s.removeShelf(record.ID); err != nil {
		return ShelfDeleteResult{}, s.failPatchWrite(opID, err)
	}
	s.finalizeOperation(opID, func(op *GitOperation) {
		op.Status = GitOpSucceeded
		op.Summary = summary
	})
	return ShelfDeleteResult{OperationID: opID, ShelfID: record.ID, Summary: summary}, nil
}
