package workspace

import (
	"context"
	"fmt"
	"os"
	"strings"
)

func (s *Service) replayResetOperation(ctx context.Context, repositoryID, worktreeID string, op GitOperation) (ResetResult, error) {
	switch op.Status {
	case GitOpSucceeded, GitOpNeedsReview:
	case GitOpUncertain:
		return ResetResult{}, problemf(ErrUncertain, "%s", op.Summary)
	default:
		return ResetResult{}, replayFailureError(op)
	}
	r, err := s.repository(repositoryID)
	if err != nil {
		return ResetResult{}, err
	}
	result := ResetResult{
		OperationID: op.ID, Kind: op.Kind, Mode: op.Preview.ResetMode,
		Outcome: ResetOutcomeCompleted, Summary: op.Summary,
		Branch: op.Preview.Branch, PreviousHeadOID: op.Preview.HeadOID, HeadOID: op.ActualOID,
		RecoveryRef: op.RecoveryRef, SnapshotOID: op.SnapshotOID, SnapshotRef: op.SnapshotRef,
		RecoveryCommand: op.RecoveryCommand, RecoveryExpiresAt: op.StartedAt.Add(RecoveryRefTTL),
		DraftOutcome: op.DraftOutcome, ReviewReasons: append([]string{}, op.ReviewReasons...),
	}
	if op.Status == GitOpNeedsReview {
		result.Outcome = ResetOutcomeNeedsReview
	}
	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	if op.Kind == GitOpUndoCommit {
		if meta, err := s.readCommitFullMeta(readCtx, r.entry.AnchorPath, op.Preview.HeadOID); err == nil {
			result.CommitMessage = meta.Message
		}
	}
	if err := acquire(readCtx, r); err == nil {
		if tree, err := s.currentTree(readCtx, r, worktreeID); err == nil {
			result.Worktree = s.withLastCommit(readCtx, r, tree)
		}
		release(r)
	}
	return result, nil
}

// reconcileResetOperation settles a reset the previous process did not
// finish recording. It only reads: a reset is never repeated or completed,
// the entry keeps the recovery refs and command instead.
func (s *Service) reconcileResetOperation(ctx context.Context, r *repositoryState, op *GitOperation) {
	uncertain := func(reason string) {
		op.Status = GitOpUncertain
		op.Summary = "服务重启后" + reason
		op.ReviewReasons = []string{op.Summary}
	}
	cwd := op.Preview.WorktreePath
	if info, err := os.Stat(cwd); cwd == "" || err != nil || !info.IsDir() {
		uncertain("工作树不可达，无法确认重置结果")
		return
	}
	branch, _, branchErr := s.symbolicRefHead(ctx, cwd)
	headOID, headErr := s.resolveCommitReadOnly(ctx, cwd, "HEAD")
	ref := "refs/heads/" + op.Preview.Branch
	moves, movesErr := s.scanReflogRef(ctx, cwd, ref, resetReflogTag(op.Kind, op.ID))
	rollbacks, rollbacksErr := s.scanReflogRef(ctx, cwd, ref, resetRollbackTag(op.ID))
	if branchErr != nil || headErr != nil || movesErr != nil || rollbacksErr != nil {
		uncertain("无法读取分支或引用日志，不能确认重置结果")
		return
	}
	op.ActualOID = headOID
	inPlace := op.Preview.TargetOID == op.Preview.HeadOID
	onBranch := branch == op.Preview.Branch

	if len(rollbacks) > 0 || (!inPlace && len(moves) == 0 && onBranch && headOID == op.Preview.HeadOID) {
		op.Status = GitOpFailed
		op.FailureKind = "conflict"
		op.Summary = "服务中断时重置尚未生效，对账确认分支未移动，未提交修改未改动"
		if len(rollbacks) > 0 {
			op.Summary = "重置未完成且分支已回到原提交，未提交修改未改动"
		}
		op.RecoveryOID, op.RecoveryCommand = "", ""
		return
	}
	if !inPlace && len(moves) == 0 {
		uncertain("未找到本次重置的引用记录，且分支位置已变化，不能确认结果")
		return
	}

	switch {
	case op.Preview.ResetMode == ResetSoft:
		op.Status = GitOpSucceeded
		op.Summary = fmt.Sprintf("服务重启对账确认分支 %s 已移动到 %s", op.Preview.Branch, shortOID(op.Preview.TargetOID))
	case onBranch && headOID == op.Preview.TargetOID && s.contentMatchesTarget(ctx, r, op):
		op.Status = GitOpSucceeded
		op.Summary = fmt.Sprintf("服务重启对账确认分支 %s 与文件状态均已重置到 %s", op.Preview.Branch, shortOID(op.Preview.TargetOID))
	default:
		op.Status = GitOpNeedsReview
		op.Summary = fmt.Sprintf("服务在重置过程中中断：分支已移动到 %s，但暂存区或工作区可能未更新完，或之后又有改动；请核对文件，%s", shortOID(op.Preview.TargetOID), recoveryCaveat(op.Preview.ResetMode))
		op.ReviewReasons = []string{op.Summary}
	}
	if op.Kind == GitOpUndoCommit {
		s.reconcileUndoDraft(ctx, cwd, op)
	}
}

// contentMatchesTarget reports whether the index, and for a hard reset the
// tracked files too, hold exactly the target commit.
func (s *Service) contentMatchesTarget(ctx context.Context, r *repositoryState, op *GitOperation) bool {
	tree, err := s.currentTree(ctx, r, op.WorktreeID)
	if err != nil || tree.Error != "" || tree.Changes == nil || tree.Changes.Staged > 0 || tree.Changes.Conflicted > 0 {
		return false
	}
	return op.Preview.ResetMode == ResetMixed || tree.Changes.Unstaged == 0
}

func (s *Service) reconcileUndoDraft(ctx context.Context, cwd string, op *GitOperation) {
	op.DraftOutcome = DraftOutcomeUnknown
	if meta, err := s.readCommitFullMeta(ctx, cwd, op.Preview.HeadOID); err == nil {
		subject, body := splitCommitMessage(meta.Message)
		draft := s.storedCommitDraft(op.RepositoryID, op.WorktreeID)
		if draft.Subject == subject && strings.TrimRight(draft.Body, "\n") == body {
			op.DraftOutcome = DraftOutcomeRestored
			return
		}
	}
	op.Summary += fmt.Sprintf("；原提交说明可能未写回草稿，可运行 git show %s 查看", shortOID(op.Preview.HeadOID))
}
