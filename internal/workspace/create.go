package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/pathutil"
)

func (s *Service) CreateWorktree(ctx context.Context, repositoryID string, req CreateRequest) (Worktree, error) {
	check, err := s.checkCreationUpstream(ctx, repositoryID, req)
	if err != nil {
		return Worktree{}, err
	}
	useClone := req.Mode == "new" && s.cloneEnabled != nil && s.cloneEnabled()
	timeout := writeTimeout
	if useClone {
		// Large prepared checkouts can exceed the batch Git operation deadline.
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r, err := s.repository(repositoryID)
	if err != nil {
		return Worktree{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return Worktree{}, err
	}
	defer release(r)
	repository, err := s.currentWorktrees(ctx, r)
	if err != nil {
		return Worktree{}, err
	}
	if req.Mode != "new" && req.Mode != "existing" && req.Mode != "orphan" {
		return Worktree{}, problemf(ErrInvalid, "请选择新分支或已有本地分支")
	}
	if err := s.validBranch(ctx, r.entry.AnchorPath, req.Branch); err != nil {
		return Worktree{}, err
	}
	if req.Path == "" {
		return Worktree{}, problemf(ErrInvalid, "请明确选择工作树目标路径")
	}
	path, err := canonicalTarget(req.Path)
	if err != nil {
		return Worktree{}, problemf(ErrInvalid, "目标路径无效: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return Worktree{}, problemf(ErrConflict, "目标路径已存在或无法确认可用，不会覆盖")
	}
	// Read other registered Git inventories without taking their operation gates;
	// otherwise simultaneous creations in two repositories could deadlock.
	s.mu.Lock()
	entries := append([]*repositoryState(nil), s.entries...)
	s.mu.Unlock()
	for _, other := range entries {
		if overlap(other.entry.AnchorPath, path) || overlap(other.entry.CommonDir, path) {
			return Worktree{}, problemf(ErrConflict, "目标与已注册仓库目录相互嵌套: %s", other.entry.AnchorPath)
		}
		trees := repository.Worktrees
		if other != r {
			data, err := s.git(ctx, other.entry.AnchorPath, "worktree", "list", "--porcelain", "-z")
			if err != nil {
				continue
			}
			trees, err = parseWorktrees(data, other.entry.ID)
			trees = s.appendCowTrees(ctx, other, trees)
			if err != nil {
				continue
			}
		}
		for _, tree := range trees {
			if overlap(tree.Path, path) {
				return Worktree{}, problemf(ErrConflict, "目标与已有工作树相互嵌套: %s", tree.Path)
			}
		}
	}
	for _, tree := range repository.Worktrees {
		if tree.CopyOnWrite && tree.Branch != nil && *tree.Branch == req.Branch {
			return Worktree{}, problemf(ErrConflict, "分支已被工作树占用: %s", tree.Path)
		}
	}
	branches, err := s.branches(ctx, r, repository)
	if err != nil {
		return Worktree{}, err
	}
	exists := false
	for _, branch := range branches.Branches {
		if branch.Name == req.Branch {
			exists = true
			if req.Mode == "existing" && len(branch.WorktreePaths) > 0 {
				return Worktree{}, problemf(ErrConflict, "分支已被工作树占用: %s", req.Branch)
			}
		}
	}
	isUnbornRepo := branches.DefaultBase == nil && len(branches.Branches) == 0 && len(branches.Bases) == 0
	if err := s.validateCreationUpstream(ctx, r, req, check); err != nil {
		return Worktree{}, err
	}
	var cloneOID string
	argv := []string{"worktree", "add", "--no-guess-remote"}
	switch {
	case req.Mode == "orphan" || (req.Mode == "new" && req.Base == "" && isUnbornRepo):
		if exists {
			return Worktree{}, problemf(ErrConflict, "分支已存在，请选择已有本地分支模式")
		}
		if req.Base != "" {
			return Worktree{}, problemf(ErrInvalid, "空仓或孤立分支模式不能指定基线")
		}
		argv = append(argv, "--orphan", "-b", req.Branch, "--", path)
	case req.Mode == "new":
		if exists {
			return Worktree{}, problemf(ErrConflict, "分支已存在，请选择已有本地分支模式")
		}
		if check.base == "" || strings.HasPrefix(check.base, "-") || strings.ContainsRune(check.base, '\x00') {
			return Worktree{}, problemf(ErrInvalid, "请选择明确的本地提交基线")
		}
		oid, err := s.git(ctx, r.entry.AnchorPath, "rev-parse", "--verify", "--end-of-options", check.base+"^{commit}")
		if err != nil {
			if errorKind(err) != ErrInternal {
				return Worktree{}, err
			}
			return Worktree{}, problemf(ErrInvalid, "基线无法解析为本地提交: %v", err)
		}
		cloneOID = outputLine(oid)
		argv = append(argv, "-b", req.Branch, "--", path, outputLine(oid))
	default:
		if req.Base != "" {
			return Worktree{}, problemf(ErrInvalid, "已有分支模式不能指定基线")
		}
		if !exists {
			return Worktree{}, problemf(ErrNotFound, "本地分支不存在")
		}
		argv = append(argv, "--", path, req.Branch)
	}
	if err := s.beginStart(path); err != nil {
		return Worktree{}, err
	}
	defer s.endStart(path)
	advanced := req.Mode == "existing" && check.useUpstream
	if advanced {
		// Compare-and-swap cannot overwrite commits made since confirmation.
		if _, err := s.git(ctx, r.entry.AnchorPath, "update-ref", check.source.ref, check.source.upstreamHead, check.source.head); err != nil {
			return Worktree{}, problemf(ErrConflict, "已有分支已变化，未快进: %v", err)
		}
	}
	var reason string
	var created bool
	var operationErr error
	if useClone && cloneOID != "" {
		created, operationErr = s.tryCow(ctx, r, path, req.Branch, cloneOID)
	}
	switch {
	case errors.Is(operationErr, syscall.EXDEV):
		reason = "cross-volume"
	case pathutil.CloneUnsupported(operationErr):
		reason = "unsupported"
	case errors.Is(operationErr, errCloneLayout):
		reason = "layout"
	}
	if reason != "" {
		operationErr = nil
	}
	if !created && operationErr == nil {
		_, operationErr = s.git(ctx, r.entry.AnchorPath, argv...)
	}
	if operationErr == nil && reason != "" {
		admin, err := worktreeGitDir(path)
		if err == nil && within(filepath.Join(r.entry.CommonDir, "worktrees"), admin) {
			_, operationErr = s.git(ctx, path, "config", "--file", filepath.Join(admin, "webmux-creation"), "webmux.fallback", reason)
		}
	}
	r.markSnapshotDirty()
	// Cancellation is not evidence that Git made no changes. A fresh bounded
	// read uses its own context; no rollback deletes branches or directories.
	refreshCtx, refreshCancel := context.WithTimeout(context.Background(), readTimeout)
	defer refreshCancel()
	actual, readErr := s.currentWorktrees(refreshCtx, r)
	if operationErr != nil {
		if advanced && readErr == nil {
			found := false
			for _, tree := range actual.Worktrees {
				if tree.Path == path {
					found = true
				}
			}
			if !found {
				// Only undo our own fast-forward, never a concurrent ref update.
				if _, err := s.git(refreshCtx, r.entry.AnchorPath, "update-ref", check.source.ref, check.source.head, check.source.upstreamHead); err != nil {
					return Worktree{}, problemf(ErrConflict, "创建失败，分支已被并发修改；请刷新: %v", err)
				}
			}
		}
		category := errorKind(operationErr)
		if category == ErrInternal {
			category = ErrConflict
		}
		return Worktree{}, problemf(category, "%v；请刷新实际工作树/分支，可能存在残留", operationErr)
	}
	if readErr != nil {
		return Worktree{}, problemf(ErrConflict, "Git 创建已完成但刷新失败: %v", readErr)
	}
	for i := range actual.Worktrees {
		if actual.Worktrees[i].Path == path {
			s.populateWorktreeStatus(refreshCtx, r.entry.CommonDir, &actual.Worktrees[i])
			s.fillLastCommits(refreshCtx, r.entry.AnchorPath, actual.Worktrees[i:i+1])
			tree := actual.Worktrees[i]
			s.recordManagedWorktree(r, actual, tree.ID)
			s.captureWorktreeCreateBaseline(refreshCtx, r, repositoryID, tree)
			s.notifyWorkspaces()
			return tree, nil
		}
	}
	return Worktree{}, problemf(ErrConflict, "Git 创建后未发现目标，请刷新实际状态")
}
