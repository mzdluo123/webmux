package workspace

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// PatchExport is a patch document for download.
type PatchExport struct {
	FileName string
	SHA256   string
	Patch    []byte
	Files    []PatchFile
	Warnings []Issue
}

// exportSide collects the staged and unstaged selection of one path.
type exportSide struct {
	staged   *selectedChange
	unstaged *selectedChange
}

// ExportPatch renders the selected changes as one patch without writing to
// the worktree, the index or any store. Selecting the staged and the unstaged
// change of a file yields its combined change since HEAD.
func (s *Service) ExportPatch(ctx context.Context, repositoryID, worktreeID string, selection ChangeSelection) (PatchExport, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	loc, err := s.locateEditableWorktree(ctx, repositoryID, worktreeID)
	if err != nil {
		return PatchExport{}, err
	}
	if err := s.acquireWorktreeWrite(ctx, loc.Path); err != nil {
		return PatchExport{}, err
	}
	defer s.releaseWorktreeWrite(loc.Path)
	headOID, err := s.resolveCommitReadOnly(ctx, loc.Path, "HEAD")
	if err != nil {
		return PatchExport{}, err
	}
	plan, err := s.planExport(ctx, loc, headOID, selection)
	if err != nil {
		return PatchExport{}, err
	}
	if len(plan.blockers) > 0 {
		return PatchExport{}, problemf(ErrBlocked, "%s", issueMessages(plan.blockers))
	}
	return PatchExport{
		FileName: patchFileName(filepath.Base(loc.Path), time.Now()),
		SHA256:   digestHex(plan.patch),
		Patch:    plan.patch,
		Files:    required(plan.files),
		Warnings: required(plan.warnings),
	}, nil
}

func required[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// patchFileName keeps letters, digits and a few separators of a label.
func patchFileName(label string, at time.Time) string {
	clean := strings.Trim(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 0x20 || r == 0x7f {
			return '-'
		}
		return r
	}, label), " .-")
	if runes := []rune(clean); len(runes) > 60 {
		clean = string(runes[:60])
	}
	return firstNonEmpty(clean, "changes") + "-" + at.Format("20060102-150405") + ".patch"
}

func (s *Service) planExport(ctx context.Context, loc WorktreeLocation, headOID string, selection ChangeSelection) (patchPlan, error) {
	changes, blockers, err := s.resolveSelection(ctx, loc, headOID, selection, false)
	plan := patchPlan{blockers: blockers}
	if err != nil || len(blockers) > 0 {
		return plan, err
	}
	paths := selectionPaths(changes)
	scratch, err := s.newPatchScratch(ctx, loc, paths)
	if err != nil {
		return plan, err
	}
	defer scratch.close()
	sides := make(map[string]*exportSide, len(paths))
	for i := range changes {
		change := &changes[i]
		side := sides[change.id.Path]
		if side == nil {
			side = &exportSide{}
			sides[change.id.Path] = side
		}
		if change.id.Area == StageAreaStaged {
			side.staged = change
		} else {
			side.unstaged = change
		}
	}
	reader := newPatchReader(loc.Path, scratch)
	var before, after []stagedLeaf
	for _, path := range paths {
		from, to, issue, err := s.exportLeaves(ctx, loc, headOID, reader, sides[path], &plan)
		if err != nil {
			return plan, err
		}
		if issue != nil {
			plan.blockers = append(plan.blockers, *issue)
			continue
		}
		before = append(before, from...)
		after = append(after, to...)
	}
	if len(plan.blockers) > 0 {
		return plan, nil
	}
	return plan, s.renderPatch(ctx, scratch, &plan, dedupeLeaves(before), after, true)
}

// exportLeaves returns the tree entries before and after one path's change.
func (s *Service) exportLeaves(ctx context.Context, loc WorktreeLocation, headOID string, reader *patchReader, side *exportSide, plan *patchPlan) (before, after []stagedLeaf, issue *Issue, err error) {
	add := func(list []stagedLeaf, path, mode, oid string) []stagedLeaf {
		if mode == "" {
			return list
		}
		return append(list, stagedLeaf{path: path, mode: mode, oid: oid})
	}
	var target selectedChange
	if side.staged != nil {
		id := side.staged.id
		target = *side.staged
		before = add(before, id.Path, id.BaseMode, id.BaseOID)
		if id.OldPath != "" && id.OldPath != id.Path {
			before = add(before, id.OldPath, id.OldBaseMode, id.OldBaseOID)
			// A copy keeps its source, a rename does not.
			source, err := s.readIndexEntry(ctx, loc.Path, id.OldPath)
			if err != nil {
				return nil, nil, nil, err
			}
			if source.mode != "" {
				after = add(after, id.OldPath, id.OldBaseMode, id.OldBaseOID)
			}
		}
		if reader.scratch.filtered[id.Path] {
			plan.warnings = append(plan.warnings, Issue{Code: issuePatchFilter, Path: id.Path, Message: id.Path + " 由 Git 过滤器管理，补丁只包含暂存区中的指针内容"})
		}
	}
	if side.unstaged != nil {
		id := side.unstaged.id
		if side.staged == nil {
			before = add(before, id.Path, id.BaseMode, id.BaseOID)
			staged, err := s.pathStaged(ctx, loc.Path, headOID, id)
			if err != nil {
				return nil, nil, nil, err
			}
			if staged {
				plan.warnings = append(plan.warnings, Issue{Code: issuePatchIndex, Path: id.Path, Message: id.Path + " 另有已暂存的修改；补丁以暂存区版本为基线，不包含这部分"})
			}
		} else if side.staged.id.TargetOID != id.BaseOID || side.staged.id.TargetMode != id.BaseMode {
			return nil, nil, nil, problemf(ErrStale, "文件 %s 的暂存区内容已变化，请刷新后重试", id.Path)
		}
		target = *side.unstaged
	}
	id := target.id
	mode, oid := id.TargetMode, id.TargetOID
	switch {
	case target.partial:
		if oid, err = reader.scratch.store(ctx, id.Path, mode, target.text); err != nil {
			return nil, nil, nil, err
		}
	case id.Area == StageAreaUnstaged:
		current, issue, err := reader.read(ctx, id.Path, id.BaseMode)
		if err != nil || issue != nil {
			return nil, nil, issue, err
		}
		if current.sum != id.TargetSHA256 {
			return nil, nil, nil, problemf(ErrStale, "文件 %s 的内容已变化，请刷新后重试", id.Path)
		}
		mode, oid = current.mode, current.oid
	}
	return before, add(after, id.Path, mode, oid), nil, nil
}

// pathStaged reports whether the index entry an unstaged change builds on
// differs from HEAD.
func (s *Service) pathStaged(ctx context.Context, cwd, headOID string, id StageFileIdentity) (bool, error) {
	mode, oid, err := s.readHeadTreeEntry(ctx, cwd, headOID, id.Path)
	return mode != id.BaseMode || oid != id.BaseOID, err
}

// dedupeLeaves drops the repeated source entries of several copies.
func dedupeLeaves(leaves []stagedLeaf) []stagedLeaf {
	slices.SortStableFunc(leaves, func(a, b stagedLeaf) int { return strings.Compare(a.path, b.path) })
	return slices.CompactFunc(leaves, func(a, b stagedLeaf) bool { return a.path == b.path })
}
