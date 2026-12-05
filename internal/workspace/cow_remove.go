package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// A private checkout is disposable once every live local ref and HEAD can
// be recovered. Existing removal previews still protect files and sessions.
func (s *Service) checkCowRecovery(ctx context.Context, r *repositoryState, tree Worktree) error {
	list, err := s.git(ctx, tree.Path, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return err
	}
	trees, err := parseWorktrees(list, r.entry.ID)
	if err != nil {
		return err
	}
	if len(trees) != 1 {
		return problemf(ErrConflict, "副本仍关联其他 Git 工作树，请先释放关联工作树")
	}
	refs, err := s.git(ctx, tree.Path, "for-each-ref", "--format=%(objectname)", "refs/heads", "refs/tags", "refs/stash")
	if err != nil {
		return err
	}
	if tree.Head == nil {
		return ErrConflict
	}
	tips := append(strings.Fields(string(refs)), *tree.Head)
	refsRemote := map[string]string{}
	var checkedRemote bool
	seen := map[string]bool{}
	for _, tip := range tips {
		if seen[tip] {
			continue
		}
		seen[tip] = true
		source, err := s.git(ctx, r.entry.AnchorPath, "for-each-ref", "--contains", tip, "--count=1", "--format=%(refname)")
		if err == nil && len(source) > 0 {
			continue
		}
		candidates, err := s.git(ctx, tree.Path, "for-each-ref", "--contains", tip, "--format=%(refname) %(objectname)", "refs/remotes/origin")
		if err != nil || len(candidates) == 0 {
			return errors.New("副本包含仅在本地可达的提交，请先推送再释放")
		}
		if !checkedRemote {
			remote, err := s.git(ctx, tree.Path, "ls-remote", "--heads", "origin")
			if err != nil {
				return errors.New("无法确认远端提交，请检查连接后重试")
			}
			for line := range strings.SplitSeq(string(remote), "\n") {
				oid, ref, ok := strings.Cut(line, "\t")
				if ok {
					refsRemote[ref] = oid
				}
			}
			checkedRemote = true
		}
		saved := false
		for line := range strings.SplitSeq(string(candidates), "\n") {
			ref, oid, ok := strings.Cut(line, " ")
			if ok && refsRemote["refs/heads/"+strings.TrimPrefix(ref, "refs/remotes/origin/")] == oid {
				saved = true
				break
			}
		}
		if !saved {
			return errors.New("远端分支已变化，请先确认副本提交已经推送")
		}
	}
	return nil
}

func (s *Service) cowIdentity(r *repositoryState, tree Worktree, id *identity) error {
	for _, c := range s.cowRecords(r) {
		if c.Path == tree.Path && c.matches(tree.Path) {
			id.adminPath = filepath.Join(tree.Path, ".git")
			var err error
			id.admin, err = id.hold(id.adminPath)
			if err != nil {
				return err
			}
			id.common = id.admin
			id.gitFile, err = id.hold(filepath.Join(id.adminPath, cowMarker))
			id.gitContents = c.Token
			return err
		}
	}
	return os.ErrNotExist
}

func (s *Service) deleteTree(ctx context.Context, r *repositoryState, tree Worktree, force bool) error {
	if tree.CopyOnWrite {
		return s.removeCowDirectory(r, tree.Path)
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, "--", tree.Path)
	_, err := s.git(ctx, r.entry.AnchorPath, args...)
	return err
}
