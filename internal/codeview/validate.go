package codeview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// revParseWorktreePaths resolves inside-git-dir status, worktree root, common
// git dir, and absolute git dir in a single git rev-parse invocation, falling
// back to separate invocations only when a path contains a literal newline.
func revParseWorktreePaths(ctx context.Context, dir string) (insideGitDir bool, topRaw, commonRaw, gitDirRaw string, err error) {
	out, e := git(ctx, dir, "rev-parse", "--path-format=absolute", "--is-inside-git-dir", "--show-toplevel", "--git-common-dir", "--absolute-git-dir")
	if e != nil {
		return false, "", "", "", e
	}
	parts := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	if len(parts) == 4 {
		return strings.TrimRight(parts[0], "\r") == "true", strings.TrimRight(parts[1], "\r"), strings.TrimRight(parts[2], "\r"), strings.TrimRight(parts[3], "\r"), nil
	}
	inside, e := git(ctx, dir, "rev-parse", "--is-inside-git-dir")
	if e != nil {
		return false, "", "", "", e
	}
	if strings.TrimSpace(string(inside)) == "true" {
		return true, "", "", "", nil
	}
	top, e := git(ctx, dir, "rev-parse", "--show-toplevel")
	if e != nil {
		return false, "", "", "", e
	}
	topRaw = strings.TrimRight(string(top), "\r\n")
	common, e := git(ctx, topRaw, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if e != nil {
		return false, "", "", "", e
	}
	absDir, e := git(ctx, topRaw, "rev-parse", "--path-format=absolute", "--absolute-git-dir")
	if e != nil {
		return false, "", "", "", e
	}
	return false, topRaw, strings.TrimRight(string(common), "\r\n"), strings.TrimRight(string(absDir), "\r\n"), nil
}

func (s *Service) validate(ctx context.Context, b *binding) error {
	if b.Kind == "repository" || b.Kind == "bare" {
		if b.commonDir == "" {
			return problemf(ErrConflict, "仓库目录身份缺失")
		}
		commonInfo, err := os.Stat(b.commonDir)
		if err != nil || !commonInfo.IsDir() || !os.SameFile(commonInfo, b.commonIdentity) {
			return problemf(ErrConflict, "仓库 common directory 已改变或替换")
		}
		common, e := git(ctx, b.commonDir, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if e != nil {
			return e
		}
		commonPath, e := filepath.EvalSymlinks(strings.TrimSuffix(string(common), "\n"))
		if e != nil || commonPath != b.commonDir {
			return problemf(ErrConflict, "仓库 common directory 已改变")
		}
		return nil
	}
	stat, err := os.Lstat(b.Root)
	if err != nil || !stat.IsDir() || !os.SameFile(b.identity, stat) {
		return problemf(ErrConflict, "浏览根身份已失效")
	}
	if b.Diff {
		_, topRaw, commonRaw, gitDirRaw, e := revParseWorktreePaths(ctx, b.Root)
		if e != nil {
			return e
		}
		actual, e := filepath.EvalSymlinks(topRaw)
		if e != nil || actual != b.Root {
			return problemf(ErrConflict, "工作树根来源已改变")
		}
		commonPath, e := filepath.EvalSymlinks(commonRaw)
		if e != nil || commonPath != b.gitDirs[1] {
			return problemf(ErrConflict, "仓库 common directory 已改变")
		}
		commonInfo, e := os.Stat(commonPath)
		if e != nil || !os.SameFile(commonInfo, b.commonIdentity) {
			return problemf(ErrConflict, "仓库 common directory 已替换")
		}
		p, e := filepath.EvalSymlinks(gitDirRaw)
		if e != nil || p != b.gitDirs[0] {
			return problemf(ErrConflict, "Git 来源身份已改变")
		}
		stat, e = os.Stat(p)
		if e != nil || !os.SameFile(stat, b.gitIdentity) {
			return problemf(ErrConflict, "Git 管理目录已替换")
		}
	}
	return nil
}
