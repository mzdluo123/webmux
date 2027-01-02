package workspace

import (
	"context"
	"log/slog"

	"github.com/rainchan/webmux/internal/worktreefs"
)

// reconcilePatchOperation settles a shelf or patch write a restart
// interrupted. It only reads the worktree and never deletes an entry.
func (s *Service) reconcilePatchOperation(ctx context.Context, r *repositoryState, op *GitOperation) {
	review := func(kind, summary string) {
		op.Status, op.FailureKind, op.Summary = GitOpNeedsReview, kind, summary
		op.ReviewReasons = []string{summary}
	}
	fail := func(summary string) {
		op.Status, op.FailureKind, op.Summary = GitOpFailed, "interrupted", summary
	}
	if op.Kind == GitOpPatchApply {
		op.Status = GitOpUncertain
		op.Summary = "服务重启时补丁可能只写入了部分文件，请对照原补丁核对（" + op.Summary + "）"
		return
	}
	record, err := s.shelfRecord(r.entry.CommonDir, op.Preview.Target)
	if err != nil && errorKind(err) != ErrNotFound {
		op.Status = GitOpUncertain
		op.Summary = "搁置架存储不可用，无法核对上次操作"
		return
	}
	missing := err != nil
	switch op.Kind {
	case GitOpShelfDelete:
		if !missing {
			fail("服务重启时条目尚未删除")
			return
		}
		op.Status, op.Summary = GitOpSucceeded, "搁置条目已删除"
	case GitOpShelfCreate:
		if missing {
			fail("服务重启时搁置尚未保存，工作树未改动")
			return
		}
		switch shelfPresence(op.Preview.WorktreePath, record) {
		case shelfAllRemaining:
			if err := s.completeShelf(record.ID); err != nil {
				slog.Warn("failed to complete interrupted shelf entry", "id", record.ID, "err", err)
			}
			op.Status, op.Summary = GitOpSucceeded, "已搁置「"+record.Name+"」"
		case shelfAllShelved:
			review("interrupted", "搁置「"+record.Name+"」在移出文件前中断：工作树仍保留全部修改，搁置架中的条目是一份副本")
		default:
			review("interrupted", "搁置「"+record.Name+"」只移出了部分文件：完整补丁已保存在搁置架，请核对工作树")
		}
	case GitOpShelfApply:
		if missing {
			op.Status, op.Summary = GitOpSucceeded, "搁置已取回"
			return
		}
		patch, err := record.patchBytes()
		if err != nil {
			review("interrupted", err.Error())
			return
		}
		applies, err := s.checkPatch(ctx, op.Preview.WorktreePath, patch, false)
		if err == nil && applies == "" {
			fail("服务重启时搁置「" + record.Name + "」尚未取回，条目仍保留")
			return
		}
		reverses, reverseErr := s.checkPatch(ctx, op.Preview.WorktreePath, patch, true)
		if err == nil && reverseErr == nil && reverses == "" {
			review("interrupted", "搁置「"+record.Name+"」的修改已全部取回，条目仍保留，确认后可删除")
			return
		}
		review("interrupted", "搁置「"+record.Name+"」可能只取回了部分文件，条目仍保留，请核对工作树")
	}
}

const (
	shelfMixed = iota
	shelfAllRemaining
	shelfAllShelved
)

// shelfPresence compares every path of an entry with the exact digests
// recorded for both states.
func shelfPresence(root string, record shelfRecord) int {
	remaining, shelved := 0, 0
	for _, file := range record.Files {
		snapshot, err := worktreefs.ReadEntry(root, file.Path, maxPatchFileBytes)
		if err != nil {
			return shelfMixed
		}
		mode, sum := "", snapshot.SHA256()
		switch {
		case snapshot.Symlink:
			mode = "120000"
		case snapshot.Exists && snapshot.Perm&0o111 != 0:
			mode = "100755"
		case snapshot.Exists:
			mode = "100644"
		}
		// Without core.fileMode the recorded modes come from the index, so a
		// mode counts only when it is what distinguishes the two sides.
		modeMatters := file.OldMode != file.NewMode
		if sum == file.RemainingSHA256 && (!modeMatters || mode == file.OldMode) {
			remaining++
		} else if sum == file.ShelvedSHA256 && (!modeMatters || mode == file.NewMode) {
			shelved++
		}
	}
	switch len(record.Files) {
	case remaining:
		return shelfAllRemaining
	case shelved:
		return shelfAllShelved
	}
	return shelfMixed
}
