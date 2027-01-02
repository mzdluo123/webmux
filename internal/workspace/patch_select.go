package workspace

import (
	"context"
	"fmt"
	"path"
	"slices"
)

// ChangeSelection names changes by the snapshot identities a client saw:
// whole files, or hunks or lines of exactly one file.
type ChangeSelection struct {
	Identities     []StageFileIdentity
	HunkIDs        []string
	LineSelections []LineSelection
}

func (c ChangeSelection) partial() bool { return len(c.HunkIDs) > 0 || len(c.LineSelections) > 0 }

func (c ChangeSelection) clone() ChangeSelection {
	out := ChangeSelection{Identities: slices.Clone(c.Identities), HunkIDs: slices.Clone(c.HunkIDs)}
	for _, selection := range c.LineSelections {
		out.LineSelections = append(out.LineSelections, LineSelection{HunkID: selection.HunkID, LineIndices: slices.Clone(selection.LineIndices)})
	}
	return out
}

// selectedChange is one verified selection. For a partial selection, text is
// the content with only the selected changes applied to the base, or with
// only the selected changes undone from the target.
type selectedChange struct {
	id      StageFileIdentity
	partial bool
	text    []byte
}

// resolveSelection re-reads every selected change and refuses ones that no
// longer match what the client saw. Paths patches cannot carry are returned
// as issues. undo selects which partial text is computed.
func (s *Service) resolveSelection(ctx context.Context, loc WorktreeLocation, headOID string, selection ChangeSelection, undo bool) ([]selectedChange, []Issue, error) {
	switch {
	case len(selection.Identities) == 0:
		return nil, nil, problemf(ErrInvalid, "未选择任何修改")
	case len(selection.Identities) > MaxPatchFiles:
		return nil, nil, problemf(ErrInvalid, "单次最多选择 %d 个文件", MaxPatchFiles)
	case selection.partial() && len(selection.Identities) != 1:
		return nil, nil, problemf(ErrInvalid, "代码块或行选择只能针对一个文件")
	case len(selection.HunkIDs) > 0 && len(selection.LineSelections) > 0:
		return nil, nil, problemf(ErrInvalid, "不能同时按代码块和按行选择")
	}
	type key struct {
		area StageArea
		path string
	}
	seen := make(map[key]bool, len(selection.Identities))
	changes := make([]selectedChange, 0, len(selection.Identities))
	issues := []Issue{}
	for _, want := range selection.Identities {
		if want.Area != StageAreaStaged && want.Area != StageAreaUnstaged {
			return nil, nil, problemf(ErrInvalid, "未知的修改区域")
		}
		if issue := patchPathIssue(want.Path); issue != nil {
			return nil, nil, problemf(ErrInvalid, "%s", issue.Message)
		}
		if seen[key{want.Area, want.Path}] {
			return nil, nil, problemf(ErrInvalid, "重复选择了 %s", want.Path)
		}
		seen[key{want.Area, want.Path}] = true
		diff, err := s.inspectFileLocked(ctx, loc, headOID, want.Area, want.Path, want.OldPath, "")
		if err != nil {
			return nil, nil, err
		}
		if diff.Conflicted {
			return nil, nil, problemf(ErrConflicted, "文件 %s 存在未解决的合并冲突，请在冲突解决器中处理", want.Path)
		}
		id := diff.Identity
		if id != want {
			return nil, nil, problemf(ErrStale, "文件 %s 的内容已变化，请刷新后重试", want.Path)
		}
		if id.BaseMode == "160000" || id.TargetMode == "160000" {
			issues = append(issues, *submoduleIssue(want.Path))
			continue
		}
		if diff.replacedByDir {
			issues = append(issues, Issue{Code: issuePatchOccupied, Path: want.Path, Message: fmt.Sprintf("%s 已被同名目录取代，请先处理该目录", want.Path)})
			continue
		}
		if id.BaseMode == "" && id.TargetMode == "" {
			return nil, nil, problemf(ErrStale, "文件 %s 当前没有修改，请刷新列表", want.Path)
		}
		change := selectedChange{id: id, partial: selection.partial()}
		if change.partial {
			if change.text, err = partialText(diff, selection, undo); err != nil {
				return nil, nil, err
			}
		}
		changes = append(changes, change)
	}
	return changes, issues, nil
}

func partialText(diff StagingFileDiff, selection ChangeSelection, undo bool) ([]byte, error) {
	if diff.Identity.BaseOID == "" || !diff.HunkStageAvailable {
		return nil, problemf(ErrConflict, "文件 %s 只能整文件选择: %s", diff.Identity.Path, firstNonEmpty(diff.DegradeReason, "未跟踪文件没有基线"))
	}
	if len(selection.LineSelections) > 0 {
		lines, err := validateLineSelections(diff.Hunks, selection.LineSelections)
		if err != nil {
			return nil, err
		}
		return spliceLineSelections(diff.baseBytes, diff.targetBytes, lines, !undo), nil
	}
	chosen, err := validateRequestedHunks(diff.Hunks, selection.HunkIDs)
	if err != nil {
		return nil, err
	}
	if undo {
		kept := make(map[string]bool, len(diff.Hunks))
		for _, hunk := range diff.Hunks {
			kept[hunk.ID] = !chosen[hunk.ID]
		}
		chosen = kept
	}
	return spliceHunkSubset(diff.baseBytes, diff.targetBytes, chosen), nil
}

func selectionPaths(changes []selectedChange) []string {
	paths := make([]string, 0, len(changes))
	for _, change := range changes {
		if !slices.Contains(paths, change.id.Path) {
			paths = append(paths, change.id.Path)
		}
	}
	slices.Sort(paths)
	return paths
}

// planShelf computes the patch that recreates the selected changes and the
// transitions that take them out of the worktree. The patch is applied to the
// remaining state in scratch and must reproduce the current state exactly.
func (s *Service) planShelf(ctx context.Context, loc WorktreeLocation, headOID string, selection ChangeSelection) (patchPlan, error) {
	for _, id := range selection.Identities {
		if id.Area != StageAreaUnstaged {
			return patchPlan{}, problemf(ErrInvalid, "搁置仅接受未暂存和未跟踪的修改，请先取消暂存 %s", id.Path)
		}
	}
	changes, blockers, err := s.resolveSelection(ctx, loc, headOID, selection, true)
	plan := patchPlan{blockers: blockers}
	if err != nil || len(blockers) > 0 {
		return plan, err
	}
	scratch, err := s.newPatchScratch(ctx, loc, selectionPaths(changes))
	if err != nil {
		return plan, err
	}
	defer scratch.close()
	if len(scratch.converted) > 0 && len(changes) > 1 {
		for _, change := range changes {
			if path.Base(change.id.Path) == ".gitattributes" {
				plan.blockers = append(plan.blockers, Issue{Code: issuePatchEOL, Path: change.id.Path, Message: change.id.Path + " 决定其他所选文件的行尾转换，请单独搁置"})
			}
		}
	}
	reader := newPatchReader(loc.Path, scratch)
	var before, after []stagedLeaf
	for _, change := range changes {
		transition, issue, err := s.shelfTransition(ctx, reader, change)
		if err != nil {
			return plan, err
		}
		if issue != nil {
			plan.blockers = append(plan.blockers, *issue)
			continue
		}
		if transition.from.mode == transition.to.mode && transition.from.sum == transition.to.sum {
			return plan, problemf(ErrStale, "文件 %s 与暂存区一致，没有可搁置的修改，请刷新列表", change.id.Path)
		}
		plan.transitions = append(plan.transitions, transition)
		if side := transition.from; side.exists() {
			after = append(after, stagedLeaf{mode: side.mode, oid: side.oid, path: transition.path})
		}
		if side := transition.to; side.exists() {
			before = append(before, stagedLeaf{mode: side.mode, oid: side.oid, path: transition.path})
		}
	}
	if len(plan.blockers) > 0 {
		return plan, nil
	}
	return plan, s.renderPatch(ctx, scratch, &plan, before, after, false)
}

func (s *Service) shelfTransition(ctx context.Context, reader *patchReader, change selectedChange) (patchTransition, *Issue, error) {
	id := change.id
	transition := patchTransition{path: id.Path}
	current, issue, err := reader.read(ctx, id.Path, id.BaseMode)
	if err != nil || issue != nil {
		return transition, issue, err
	}
	if current.sum != id.TargetSHA256 {
		return transition, nil, problemf(ErrStale, "文件 %s 的内容已变化，请刷新后重试", id.Path)
	}
	same, err := reader.reproducible(ctx, id.Path, current)
	if err != nil {
		return transition, nil, err
	}
	if !same {
		return transition, &Issue{Code: issuePatchEOL, Path: id.Path, Message: fmt.Sprintf("%s 的行尾或关键字转换不可逆，补丁无法逐字节还原其当前内容", id.Path)}, nil
	}
	mode, oid := id.BaseMode, id.BaseOID
	if change.partial {
		mode = current.mode
		if oid, err = reader.scratch.store(ctx, id.Path, mode, change.text); err != nil {
			return transition, nil, err
		}
	}
	remaining, issue, err := reader.blob(ctx, id.Path, mode, oid)
	transition.from, transition.to = current, remaining
	return transition, issue, err
}

// renderPatch fills the plan's patch and file list from two tree states and
// proves in scratch that Git turns the first into the second with it.
func (s *Service) renderPatch(ctx context.Context, scratch *patchScratch, plan *patchPlan, before, after []stagedLeaf, renames bool) error {
	from, err := scratch.writeTree(ctx, before)
	if err != nil {
		return err
	}
	to, err := scratch.writeTree(ctx, after)
	if err != nil {
		return err
	}
	if plan.patch, err = scratch.diff(ctx, from.oid, to.oid, renames); err != nil {
		return err
	}
	if len(plan.patch) == 0 {
		return problemf(ErrStale, "所选修改没有内容差异，请刷新列表")
	}
	if len(plan.patch) > MaxPatchBytes {
		plan.blockers = append(plan.blockers, Issue{Code: issuePatchTooLarge, Message: fmt.Sprintf(
			"补丁为 %.1f MiB，超出 %d MiB 上限，请减少所选文件", float64(len(plan.patch))/(1<<20), MaxPatchBytes>>20)})
		return nil
	}
	oid, reason, err := scratch.apply(ctx, from, plan.patch)
	if err != nil {
		return err
	}
	if oid != to.oid {
		plan.blockers = append(plan.blockers, Issue{Code: issuePatchConflict, Message: "生成的补丁无法精确还原所选修改" + reason})
		return nil
	}
	stats, err := s.patchNumstat(ctx, scratch.cwd, plan.patch, false)
	if err != nil {
		return err
	}
	changes, err := scratch.changes(ctx, from.oid, to.oid)
	if err != nil {
		return err
	}
	for _, change := range changes {
		stat := stats[change.path]
		plan.files = append(plan.files, PatchFile{
			Path: change.path, Status: change.status, OldMode: change.oldMode, NewMode: change.newMode,
			Binary: stat.binary, Additions: stat.additions, Deletions: stat.deletions,
		})
	}
	return nil
}
