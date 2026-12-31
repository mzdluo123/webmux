package workspace

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PreviewShelfCreate shows what shelving the selected unstaged and untracked
// changes would store and take out of the worktree.
func (s *Service) PreviewShelfCreate(ctx context.Context, repositoryID, worktreeID string, selection ChangeSelection) (PatchPreview, error) {
	var preview PatchPreview
	err := s.withPatchTarget(ctx, repositoryID, worktreeID, func(ctx context.Context, target patchTarget) error {
		if _, err := s.shelfRecords(); err != nil {
			return err
		}
		plan, err := s.planShelf(ctx, target.loc, target.headOID, selection)
		if err != nil {
			return err
		}
		if len(plan.blockers) == 0 && !s.shelfHasRoom(newShelfRecord(target, plan, "", "")) {
			plan.blockers = append(plan.blockers, Issue{Code: "shelf_full", Message: shelfFullError().Error()})
		}
		preview, err = s.patchPreview(target, plan, purposeShelfCreate, patchConfirmation{selection: selection.clone()})
		if err != nil {
			return err
		}
		for _, id := range selection.Identities {
			staged, err := s.pathStaged(ctx, target.loc.Path, target.headOID, id)
			if err != nil {
				return err
			}
			if staged {
				preview.StagedPaths = append(preview.StagedPaths, id.Path)
			}
		}
		return nil
	})
	return preview, err
}

// ExecuteShelfCreate stores the confirmed changes as a shelf entry, reads the
// entry back from disk and only then takes the changes out of the worktree.
func (s *Service) ExecuteShelfCreate(ctx context.Context, req PatchWriteRequest) (PatchWriteResult, error) {
	req.Name = strings.TrimSpace(req.Name)
	if !validShelfName(req.Name) {
		return PatchWriteResult{}, problemf(ErrInvalid, "请填写搁置名称（最多 %d 个字符，不含控制字符）", maxShelfNameRunes)
	}
	return s.runPatchWrite(ctx, GitOpShelfCreate, req, func(opID, reqHash string) (result PatchWriteResult, err error) {
		confirmed, err := s.takePatchConfirmation(purposeShelfCreate, req)
		if err != nil {
			return PatchWriteResult{}, err
		}
		err = s.withPatchTarget(ctx, req.RepositoryID, req.WorktreeID, func(ctx context.Context, target patchTarget) error {
			if err := target.confirmed(confirmed, req.AcknowledgeSessions); err != nil {
				return err
			}
			plan, err := s.planShelf(ctx, target.loc, target.headOID, confirmed.selection)
			if err != nil {
				return err
			}
			if len(plan.blockers) > 0 || plan.fingerprint() != confirmed.fingerprint {
				return problemf(ErrStale, "所选修改在预览后已变化，请重新预览")
			}
			result, err = s.shelve(ctx, target, plan, req, opID, reqHash)
			return err
		})
		return result, err
	})
}

func (s *Service) shelve(ctx context.Context, target patchTarget, plan patchPlan, req PatchWriteRequest, opID, reqHash string) (PatchWriteResult, error) {
	record := newShelfRecord(target, plan, opID, req.Name)
	summary := fmt.Sprintf("已搁置「%s」（%d 个文件）", req.Name, len(plan.files))
	if err := s.startPatchWrite(target, req, GitOpShelfCreate, opID, reqHash, opID, "正在搁置「"+req.Name+"」"); err != nil {
		return PatchWriteResult{}, err
	}
	if shouldAbortBeforeGit(ctx, opID) {
		return PatchWriteResult{}, errSimulatedCrash
	}
	if err := s.persistShelf(record); err != nil {
		return PatchWriteResult{}, s.failPatchWrite(opID, err)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	err := patchFault(ctx, "persisted")
	if err == nil {
		err = runTransitions(ctx, target.loc.Path, plan.transitions)
	}
	if errors.Is(err, errSimulatedCrash) {
		return PatchWriteResult{}, err
	}
	var incomplete *transitionError
	if errors.As(err, &incomplete) && len(incomplete.leftover) > 0 {
		return s.finishPatchWrite(target, opID, "", []string{
			"搁置未完成：补丁已保存在搁置架，但部分文件未能恢复，请对照条目核对：" + strings.Join(incomplete.leftover, "、"),
			incomplete.cause.Error(),
		}, shelfEntry(record)), nil
	}
	if err != nil {
		// The worktree still holds every change, so the copy is redundant.
		if removeErr := s.removeShelf(opID); removeErr != nil {
			return s.finishPatchWrite(target, opID, "", []string{
				"搁置未执行，工作树未改动；搁置架中多出一份副本，可手动删除", err.Error(),
			}, shelfEntry(record)), nil
		}
		return PatchWriteResult{}, s.failPatchWrite(opID, err)
	}
	if patchFault(ctx, "applied") != nil {
		return PatchWriteResult{}, errSimulatedCrash
	}
	if err := s.completeShelf(opID); err != nil {
		return s.finishPatchWrite(target, opID, "", []string{"修改已安全移入搁置架，但条目状态未能更新", err.Error()}, shelfEntry(record)), nil
	}
	record.State = ShelfComplete
	return s.finishPatchWrite(target, opID, summary, nil, shelfEntry(record)), nil
}

func newShelfRecord(target patchTarget, plan patchPlan, id, name string) shelfRecord {
	return shelfRecord{
		ID:           id,
		CommonDir:    target.loc.CommonDir,
		WorktreeID:   target.loc.WorktreeID,
		WorktreePath: target.loc.Path,
		Branch:       target.branch,
		HeadOID:      target.headOID,
		Name:         name,
		State:        ShelfPending,
		CreatedAt:    time.Now().UTC(),
		PatchSHA256:  digestHex(plan.patch),
		Patch:        base64.StdEncoding.EncodeToString(plan.patch),
		Files:        shelfFiles(plan),
	}
}

// shelfFiles joins the listed files with the exact on-disk digests of both
// states. In the patch's direction the shelved content is the new side.
func shelfFiles(plan patchPlan) []shelfFileRecord {
	sides := make(map[string]patchTransition, len(plan.transitions))
	for _, transition := range plan.transitions {
		sides[transition.path] = transition
	}
	files := make([]shelfFileRecord, 0, len(plan.files))
	for _, file := range plan.files {
		side := sides[file.Path]
		record := shelfFileRecord{
			Path: file.Path, Status: file.Status, OldMode: file.OldMode, NewMode: file.NewMode,
			Binary: file.Binary, Additions: file.Additions, Deletions: file.Deletions,
			ShelvedSHA256: side.from.sum, RemainingSHA256: side.to.sum,
		}
		if isRegularGitMode(side.from.mode) {
			record.Perm = uint32(side.from.perm)
		}
		files = append(files, record)
	}
	return files
}
