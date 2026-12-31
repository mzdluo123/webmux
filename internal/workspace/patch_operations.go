package workspace

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// Ledger kinds of shelf and patch writes. A shelf operation keeps the entry
// ID in its preview target.
const (
	GitOpShelfCreate = "shelf_create"
	GitOpShelfApply  = "shelf_apply"
	GitOpShelfDelete = "shelf_delete"
	GitOpPatchApply  = "patch_apply"
)

const (
	purposeShelfCreate purpose = "shelf-create"
	purposeShelfApply  purpose = "shelf-apply"
	purposePatchApply  purpose = "patch-apply"
)

const (
	// PatchCompleted and PatchNeedsReview are the outcomes of a write that
	// changed the worktree.
	PatchCompleted   = "completed"
	PatchNeedsReview = "needs_review"

	maxPatchConfirmations = 8
)

// PatchPreview is the shared preview of shelving, taking a shelf entry back
// and importing a patch.
type PatchPreview struct {
	ConfirmationID string
	ExpiresAt      *time.Time
	RepositoryID   string
	WorktreeID     string
	WorktreePath   string
	PatchSHA256    string
	PatchBytes     int
	Files          []PatchFile
	// StagedPaths are shelved paths whose staged changes stay in the index.
	StagedPaths []string
	UpdateIndex bool
	Shelf       *ShelfEntry
	Sessions    []session.Info
	Blockers    []Issue
	Warnings    []Issue
}

// PatchWriteRequest executes a confirmed preview. PatchSHA256 must repeat the
// digest the preview showed.
type PatchWriteRequest struct {
	RepositoryID        string
	WorktreeID          string
	ConfirmationID      string
	ClientRequestID     string
	PatchSHA256         string
	AcknowledgeSessions bool
	// Name labels a new shelf entry.
	Name string
	// KeepEntry leaves the shelf entry in place after taking it back.
	KeepEntry bool
}

// PatchWriteResult reports a finished write. Shelf is the entry concerned, or
// nil once it was removed or for an imported patch.
type PatchWriteResult struct {
	OperationID string
	Outcome     string
	Summary     string
	Shelf       *ShelfEntry
	Worktree    Worktree
}

// patchConfirmation is what a preview binds. The execution rebuilds the plan
// and compares its fingerprint, so file content is not retained here.
type patchConfirmation struct {
	commonDir    string
	worktreePath string
	sessions     []session.Info
	fingerprint  string
	patchSHA256  string
	selection    ChangeSelection
	shelfID      string
	patch        []byte
	updateIndex  bool
}

// patchTarget is a worktree held under both write gates.
type patchTarget struct {
	repo     *repositoryState
	loc      WorktreeLocation
	headOID  string
	branch   string
	sessions []session.Info
	blockers []Issue
}

// withPatchTarget runs fn while no other webmux write can touch the
// repository or the worktree.
func (s *Service) withPatchTarget(ctx context.Context, repositoryID, worktreeID string, fn func(context.Context, patchTarget) error) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	loc, err := s.locateEditableWorktree(ctx, repositoryID, worktreeID)
	if err != nil {
		return err
	}
	r, err := s.repository(repositoryID)
	if err != nil {
		return err
	}
	if err := acquire(ctx, r); err != nil {
		return err
	}
	defer release(r)
	if err := s.acquireWorktreeWrite(ctx, loc.Path); err != nil {
		return err
	}
	defer s.releaseWorktreeWrite(loc.Path)
	if err := verifyWorktreeSameOnDisk(loc); err != nil {
		return err
	}
	gitDir, err := worktreeGitDir(loc.Path)
	if err != nil {
		return problemf(ErrStale, "无法定位工作树 Git 目录: %v", err)
	}
	target := patchTarget{repo: r, loc: loc, sessions: s.runningSessions(loc.Path), blockers: []Issue{}}
	if err := checkWorktreeIndexLock(gitDir); err != nil {
		target.blockers = append(target.blockers, Issue{Code: issueLocked, Message: err.Error()})
	}
	if operation := detectOperationInDir(gitDir); operation != nil {
		target.blockers = append(target.blockers, Issue{Code: issueOperation, Message: fmt.Sprintf("正在进行 %s，请先完成或中止", *operation)})
	}
	if target.headOID, err = s.resolveCommitReadOnly(ctx, loc.Path, "HEAD"); err != nil {
		return err
	}
	if target.branch, _, err = s.symbolicRefHead(ctx, loc.Path); err != nil {
		return err
	}
	return fn(ctx, target)
}

// confirmed refuses a target that is no longer the previewed one.
func (t patchTarget) confirmed(c patchConfirmation, acknowledged bool) error {
	if t.loc.CommonDir != c.commonDir || t.loc.Path != c.worktreePath || !sameSessions(c.sessions, t.sessions) {
		return problemf(ErrStale, "工作树状态或活跃会话已变化，请重新预览")
	}
	if len(t.blockers) > 0 {
		return problemf(ErrBlocked, "%s", issueMessages(t.blockers))
	}
	if len(t.sessions) > 0 && !acknowledged {
		return problemf(ErrBlocked, "工作树中有运行中的会话，请确认影响后再执行")
	}
	return nil
}

// patchPreview assembles the answer of a preview and, when nothing blocks it,
// stores the confirmation.
func (s *Service) patchPreview(target patchTarget, plan patchPlan, p purpose, bind patchConfirmation) (PatchPreview, error) {
	preview := PatchPreview{
		RepositoryID: target.loc.RepositoryID,
		WorktreeID:   target.loc.WorktreeID,
		WorktreePath: target.loc.Path,
		PatchSHA256:  digestHex(plan.patch),
		PatchBytes:   len(plan.patch),
		Files:        required(plan.files),
		StagedPaths:  []string{},
		UpdateIndex:  bind.updateIndex,
		Sessions:     required(target.sessions),
		Blockers:     append(target.blockers, plan.blockers...),
		Warnings:     required(plan.warnings),
	}
	if len(target.sessions) > 0 {
		preview.Warnings = append(preview.Warnings, Issue{Code: issueSessions, Message: fmt.Sprintf(
			"工作树中有 %d 个运行中的会话，请确认它们没有正在写入这些文件", len(target.sessions))})
	}
	if len(preview.Blockers) > 0 {
		return preview, nil
	}
	bind.commonDir = target.loc.CommonDir
	bind.worktreePath = target.loc.Path
	bind.sessions = target.sessions
	bind.fingerprint = plan.fingerprint()
	bind.patchSHA256 = preview.PatchSHA256
	s.trimPatchConfirmations()
	id, expires, err := s.confirm(confirmation{purpose: p, repositoryID: target.loc.RepositoryID, worktreeID: target.loc.WorktreeID, patch: &bind})
	if err != nil {
		return PatchPreview{}, err
	}
	preview.ConfirmationID, preview.ExpiresAt = id, &expires
	return preview, nil
}

// trimPatchConfirmations bounds the imported patches held for unconfirmed
// previews by dropping the ones expiring first.
func (s *Service) trimPatchConfirmations() {
	s.coord.Lock()
	defer s.coord.Unlock()
	var ids []string
	for id, c := range s.confirmations {
		if c.patch != nil && c.patch.patch != nil {
			ids = append(ids, id)
		}
	}
	if len(ids) < maxPatchConfirmations {
		return
	}
	slices.SortFunc(ids, func(a, b string) int { return s.confirmations[a].expires.Compare(s.confirmations[b].expires) })
	for _, id := range ids[:len(ids)-maxPatchConfirmations+1] {
		s.confirmations[id].timer.Stop()
		delete(s.confirmations, id)
	}
}

// takePatchConfirmation consumes a confirmation and checks that the caller
// confirms the patch the preview showed.
func (s *Service) takePatchConfirmation(p purpose, req PatchWriteRequest) (patchConfirmation, error) {
	c, ok := s.takeConfirmation(req.ConfirmationID, p, req.RepositoryID, req.WorktreeID)
	if !ok || c.patch == nil {
		return patchConfirmation{}, problemf(ErrStale, "预览确认已过期或失效，请重新预览")
	}
	if c.patch.patchSHA256 != req.PatchSHA256 {
		return patchConfirmation{}, problemf(ErrStale, "确认的补丁与预览不一致，请重新预览")
	}
	return *c.patch, nil
}

func (s *Service) runPatchWrite(ctx context.Context, kind string, req PatchWriteRequest, execute func(opID, reqHash string) (PatchWriteResult, error)) (PatchWriteResult, error) {
	reqHash := hashOperationRequest(kind, req.RepositoryID, req.WorktreeID, req.ConfirmationID, req.PatchSHA256,
		req.Name, fmtBool(req.KeepEntry), fmtBool(req.AcknowledgeSessions))
	return runIdempotentOperation(ctx, s, req.RepositoryID, req.ClientRequestID, kind, reqHash,
		func(op GitOperation) (PatchWriteResult, error) { return s.replayPatchWrite(ctx, req, op) },
		func(opID string) (PatchWriteResult, error) { return execute(opID, reqHash) },
	)
}

// startPatchWrite records the running operation before the first change.
func (s *Service) startPatchWrite(target patchTarget, req PatchWriteRequest, kind, opID, reqHash, shelfID, summary string) error {
	return s.recordOperationStart(GitOperation{
		ID:              opID,
		RepositoryID:    req.RepositoryID,
		WorktreeID:      req.WorktreeID,
		ClientRequestID: req.ClientRequestID,
		RequestHash:     reqHash,
		Kind:            kind,
		Status:          GitOpRunning,
		ConfirmationID:  req.ConfirmationID,
		StartedAt:       time.Now().UTC(),
		Summary:         summary,
		Preview: GitOperationPreview{
			WorktreePath: target.loc.Path,
			Branch:       target.branch,
			HeadOID:      target.headOID,
			Target:       shelfID,
		},
	})
}

func (s *Service) failPatchWrite(opID string, err error) error {
	s.finalizeOperation(opID, func(op *GitOperation) {
		op.Status = GitOpFailed
		op.FailureKind = classifyFailureKind(err)
		op.Summary = err.Error()
	})
	return err
}

// finishPatchWrite closes the ledger entry. Any review reason downgrades the
// outcome so the user looks at the result.
func (s *Service) finishPatchWrite(target patchTarget, opID, summary string, reasons []string, shelf *ShelfEntry) PatchWriteResult {
	status, outcome := GitOpSucceeded, PatchCompleted
	if len(reasons) > 0 {
		status, outcome = GitOpNeedsReview, PatchNeedsReview
		summary = reasons[0]
	}
	s.finalizeOperation(opID, func(op *GitOperation) {
		op.Status = status
		op.Summary = summary
		op.ReviewReasons = reasons
	})
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	return PatchWriteResult{
		OperationID: opID,
		Outcome:     outcome,
		Summary:     summary,
		Shelf:       shelf,
		Worktree:    s.refreshWorktreeLocked(ctx, target.repo, target.loc.WorktreeID),
	}
}

func (s *Service) replayPatchWrite(ctx context.Context, req PatchWriteRequest, op GitOperation) (PatchWriteResult, error) {
	outcome := PatchCompleted
	switch op.Status {
	case GitOpSucceeded:
	case GitOpNeedsReview:
		outcome = PatchNeedsReview
	case GitOpFailed:
		return PatchWriteResult{}, replayFailureError(op)
	default:
		return PatchWriteResult{}, problemf(ErrUncertain, "%s", op.Summary)
	}
	r, err := s.repository(req.RepositoryID)
	if err != nil {
		return PatchWriteResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if err := acquire(ctx, r); err != nil {
		return PatchWriteResult{}, err
	}
	defer release(r)
	result := PatchWriteResult{OperationID: op.ID, Outcome: outcome, Summary: op.Summary}
	if record, err := s.shelfRecord(r.entry.CommonDir, op.Preview.Target); err == nil {
		result.Shelf = shelfEntry(record)
	}
	tree, err := s.currentTree(ctx, r, req.WorktreeID)
	if err == nil {
		tree = s.withLastCommit(ctx, r, tree)
	}
	result.Worktree = tree
	return result, nil
}
