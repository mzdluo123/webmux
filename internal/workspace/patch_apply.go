package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// PreviewShelfApply shows what taking a shelf entry back into a worktree of
// the same repository would change. The index is never touched.
func (s *Service) PreviewShelfApply(ctx context.Context, repositoryID, worktreeID, shelfID string) (PatchPreview, error) {
	var preview PatchPreview
	err := s.withPatchTarget(ctx, repositoryID, worktreeID, func(ctx context.Context, target patchTarget) error {
		record, err := s.shelfRecord(target.loc.CommonDir, shelfID)
		if err != nil {
			return err
		}
		plan, err := s.planShelfApply(ctx, target, record)
		if err != nil {
			return err
		}
		preview, err = s.patchPreview(target, plan, purposeShelfApply, patchConfirmation{shelfID: shelfID})
		preview.Shelf = shelfEntry(record)
		return err
	})
	return preview, err
}

func (s *Service) planShelfApply(ctx context.Context, target patchTarget, record shelfRecord) (patchPlan, error) {
	patch, err := record.patchBytes()
	if err != nil {
		return patchPlan{}, err
	}
	perms := make(map[string]os.FileMode, len(record.Files))
	files := make(map[string]shelfFileRecord, len(record.Files))
	for _, file := range record.Files {
		perms[file.Path] = os.FileMode(file.Perm)
		files[file.Path] = file
	}
	plan, err := s.planPatchApply(ctx, target.loc, patch, applyOptions{perms: perms})
	if err != nil {
		return plan, err
	}
	for _, transition := range plan.transitions {
		file := files[transition.path]
		if transition.from.sum == file.RemainingSHA256 && transition.to.sum != file.ShelvedSHA256 {
			plan.warnings = append(plan.warnings, Issue{Code: issuePatchEOL, Path: transition.path, Message: transition.path + " 的行尾转换配置在搁置后已变化，取回的行尾会与搁置前不同"})
		}
	}
	return plan, nil
}

// ExecuteShelfApply writes the previewed shelf entry into the worktree. The
// entry is removed only after every file was written, and only if asked.
func (s *Service) ExecuteShelfApply(ctx context.Context, req PatchWriteRequest) (PatchWriteResult, error) {
	return s.executePatchApply(ctx, GitOpShelfApply, purposeShelfApply, req)
}

// PreviewPatchApply checks an imported patch against the worktree. With
// updateIndex the same change also goes into the index, which requires the
// affected files to have no unstaged changes.
func (s *Service) PreviewPatchApply(ctx context.Context, repositoryID, worktreeID string, patch []byte, updateIndex bool) (PatchPreview, error) {
	if len(bytes.TrimSpace(patch)) == 0 {
		return PatchPreview{}, problemf(ErrInvalid, "补丁内容为空")
	}
	if len(patch) > MaxPatchBytes {
		return PatchPreview{}, problemf(ErrTooLarge, "补丁超过 %d MiB 上限", MaxPatchBytes>>20)
	}
	var preview PatchPreview
	err := s.withPatchTarget(ctx, repositoryID, worktreeID, func(ctx context.Context, target patchTarget) error {
		plan, err := s.planPatchApply(ctx, target.loc, patch, applyOptions{updateIndex: updateIndex})
		if err != nil {
			return err
		}
		preview, err = s.patchPreview(target, plan, purposePatchApply, patchConfirmation{patch: patch, updateIndex: updateIndex})
		return err
	})
	return preview, err
}

// ExecutePatchApply writes a previewed imported patch.
func (s *Service) ExecutePatchApply(ctx context.Context, req PatchWriteRequest) (PatchWriteResult, error) {
	return s.executePatchApply(ctx, GitOpPatchApply, purposePatchApply, req)
}

func (s *Service) executePatchApply(ctx context.Context, kind string, p purpose, req PatchWriteRequest) (PatchWriteResult, error) {
	return s.runPatchWrite(ctx, kind, req, func(opID, reqHash string) (result PatchWriteResult, err error) {
		confirmed, err := s.takePatchConfirmation(p, req)
		if err != nil {
			return PatchWriteResult{}, err
		}
		err = s.withPatchTarget(ctx, req.RepositoryID, req.WorktreeID, func(ctx context.Context, target patchTarget) error {
			if err := target.confirmed(confirmed, req.AcknowledgeSessions); err != nil {
				return err
			}
			var record *shelfRecord
			var plan patchPlan
			var err error
			if confirmed.shelfID != "" {
				found, findErr := s.shelfRecord(target.loc.CommonDir, confirmed.shelfID)
				if findErr != nil {
					return findErr
				}
				record = &found
				plan, err = s.planShelfApply(ctx, target, found)
			} else {
				plan, err = s.planPatchApply(ctx, target.loc, confirmed.patch, applyOptions{updateIndex: confirmed.updateIndex})
			}
			if err != nil {
				return err
			}
			if len(plan.blockers) > 0 || plan.fingerprint() != confirmed.fingerprint {
				return problemf(ErrStale, "工作树或补丁在预览后已变化，未写入任何文件，请重新预览")
			}
			result, err = s.applyPatchPlan(ctx, target, plan, confirmed.updateIndex, record, req, kind, opID, reqHash)
			return err
		})
		return result, err
	})
}

func (s *Service) applyPatchPlan(ctx context.Context, target patchTarget, plan patchPlan, updateIndex bool, record *shelfRecord, req PatchWriteRequest, kind, opID, reqHash string) (PatchWriteResult, error) {
	subject, shelfID := "补丁", ""
	if record != nil {
		subject, shelfID = "搁置「"+record.Name+"」", record.ID
	}
	if err := s.startPatchWrite(target, req, kind, opID, reqHash, shelfID, fmt.Sprintf("正在应用%s：%s", subject, pathSummary(plan.files))); err != nil {
		return PatchWriteResult{}, err
	}
	if shouldAbortBeforeGit(ctx, opID) {
		return PatchWriteResult{}, errSimulatedCrash
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	err := runTransitions(ctx, target.loc.Path, plan.transitions)
	if err == nil {
		if err = patchFault(ctx, "applied"); err == nil && updateIndex {
			err = s.stagePatch(ctx, target.loc.Path, plan)
		}
		if err != nil && !errors.Is(err, errSimulatedCrash) {
			err = &transitionError{cause: err, leftover: undoTransitions(target.loc.Path, plan.transitions)}
		}
	}
	if errors.Is(err, errSimulatedCrash) {
		return PatchWriteResult{}, err
	}
	var kept *ShelfEntry
	if record != nil {
		kept = shelfEntry(*record)
	}
	var incomplete *transitionError
	if errors.As(err, &incomplete) && len(incomplete.leftover) > 0 {
		return s.finishPatchWrite(target, opID, "", []string{
			"写入中断，部分文件未能恢复，请核对：" + strings.Join(incomplete.leftover, "、"),
			incomplete.cause.Error(),
		}, kept), nil
	}
	if err != nil {
		return PatchWriteResult{}, s.failPatchWrite(opID, err)
	}
	summary := fmt.Sprintf("已应用%s（%d 个文件）", subject, len(plan.files))
	if updateIndex {
		summary += "，并更新了暂存区"
	}
	if record != nil && !req.KeepEntry {
		if err := s.removeShelf(record.ID); err != nil {
			return s.finishPatchWrite(target, opID, "", []string{"修改已全部取回，但搁置条目未能删除，请手动删除", err.Error()}, kept), nil
		}
		kept = nil
	}
	return s.finishPatchWrite(target, opID, summary, nil, kept), nil
}

// stagePatch applies the patch to the real index in one atomic Git write. A
// Git that was killed may still have finished, so a failure counts only when
// the index does not hold the previewed result.
func (s *Service) stagePatch(ctx context.Context, cwd string, plan patchPlan) error {
	args := append(append([]string{}, scratchConfig...), "apply", "--cached", "--binary", "-")
	_, stderr, err := s.gitInputOutput(ctx, cwd, bytes.NewReader(plan.patch), nil, args...)
	if err == nil {
		return nil
	}
	if errorKind(err) == ErrInternal {
		return problemf(ErrConflict, "无法更新暂存区：%s", firstNonEmpty(patchComplaint(stderr), "Git 拒绝了补丁"))
	}
	paths := make([]string, 0, len(plan.transitions))
	for _, transition := range plan.transitions {
		paths = append(paths, transition.path)
	}
	checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readTimeout)
	defer cancel()
	entries, readErr := s.indexEntries(checkCtx, cwd, paths)
	if readErr != nil {
		return err
	}
	for _, transition := range plan.transitions {
		if entry := entries[transition.path]; entry.mode != transition.to.mode || entry.oid != transition.to.oid {
			return err
		}
	}
	return nil
}

const maxSummaryPaths = 5

func pathSummary(files []PatchFile) string {
	names := make([]string, 0, maxSummaryPaths)
	for _, file := range files[:min(len(files), maxSummaryPaths)] {
		names = append(names, file.Path)
	}
	text := strings.Join(names, "、")
	if len(files) > maxSummaryPaths {
		text += fmt.Sprintf(" 等 %d 个文件", len(files))
	}
	return text
}
