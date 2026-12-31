package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/rainchan/webmux/internal/pathutil"
)

// maxGuardedDirEntries bounds the entries looked at below one directory the
// target replaces with a file; a larger directory counts as in the way.
const maxGuardedDirEntries = 10000

// checkResetOverwrites blocks a reset that would lose content no snapshot
// holds. git reset --hard replaces such files without a word.
func (s *Service) checkResetOverwrites(ctx context.Context, cwd string, overview StagingOverview, state *resetState) error {
	if state.mode == ResetSoft {
		return nil
	}
	diff, err := readTargetDiff(ctx, cwd, state.targetOID)
	if err != nil {
		return err
	}
	hidden, err := s.hiddenModifiedPaths(ctx, cwd)
	if err != nil {
		return err
	}
	if state.mode == ResetMixed {
		// Only the index entries a mixed reset rewrites matter; Git would
		// refuse halfway, after the branch already moved.
		kept := hidden[:0]
		for _, path := range hidden {
			if diff.differs(path) {
				kept = append(kept, path)
			}
		}
		hidden = kept
	}
	if len(hidden) > 0 {
		state.block("hidden_changes", "以下文件标记为 assume-unchanged 且含有 Git 状态不显示的本地修改，重置会覆盖或拒绝处理它们："+listPaths(hidden)+"；请先用 git update-index --no-assume-unchanged 取消标记")
	}
	if state.mode != ResetHard {
		return nil
	}

	var added []string
	for _, entry := range overview.Unstaged {
		if entry.Status == "A" {
			added = append(added, entry.Path)
		}
	}
	if len(added) > 0 {
		state.block("intent_to_add", "以下文件仅标记为将要添加 (git add -N)，无法保存为快照："+listPaths(added)+"；请先暂存或取消标记")
	}
	inTheWay, err := s.untrackedInTheWay(ctx, cwd, diff, overview)
	if err != nil {
		return err
	}
	if len(inTheWay) > 0 {
		state.block("untracked_overwrite", "目标提交包含同名路径，以下未跟踪或被忽略的文件会被覆盖且不在快照内："+listPaths(inTheWay)+"；请先移走或提交它们")
	}
	return nil
}

func listPaths(paths []string) string {
	if len(paths) <= maxOverwrittenPaths {
		return strings.Join(paths, "、")
	}
	return fmt.Sprintf("%s 等另外 %d 个", strings.Join(paths[:maxOverwrittenPaths], "、"), len(paths)-maxOverwrittenPaths)
}

// targetDiff compares the index with a target commit's tree.
type targetDiff struct {
	// incoming maps paths only the target has to their mode there.
	incoming map[string]string
	// outgoing holds the paths only the index has.
	outgoing map[string]bool
	changed  map[string]bool
}

func (d targetDiff) differs(path string) bool {
	_, incoming := d.incoming[path]
	return incoming || d.outgoing[path] || d.changed[path]
}

func readTargetDiff(ctx context.Context, cwd, targetOID string) (targetDiff, error) {
	diff := targetDiff{incoming: map[string]string{}, outgoing: map[string]bool{}, changed: map[string]bool{}}
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, "diff-index", "--cached", "--raw", "--no-abbrev", "-z", "--no-renames", targetOID, "--")
	if err != nil {
		return diff, err
	}
	fields := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		// ":<target mode> <index mode> <target oid> <index oid> <status>"
		meta := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(meta) != 5 {
			return diff, problemf(ErrInternal, "无法解析 Git 索引差异")
		}
		switch path := fields[i+1]; meta[4] {
		case "D":
			diff.incoming[path] = meta[0]
		case "A":
			diff.outgoing[path] = true
		default:
			diff.changed[path] = true
		}
	}
	return diff, nil
}

// hiddenModifiedPaths lists files whose assume-unchanged flag hides local
// modifications from every status and snapshot command.
func (s *Service) hiddenModifiedPaths(ctx context.Context, cwd string) ([]string, error) {
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, "ls-files", "-v", "-z")
	if err != nil {
		return nil, err
	}
	var flagged []string
	for _, record := range bytes.Split(data, []byte{0}) {
		if len(record) > 2 && record[0] >= 'a' && record[0] <= 'z' {
			flagged = append(flagged, string(record[2:]))
		}
	}
	if len(flagged) == 0 {
		return nil, nil
	}
	tmp, err := pathutil.MakeTemporaryDirectory("", "webmux-index-")
	if err != nil {
		return nil, fmt.Errorf("创建 Git 索引临时目录: %w", err)
	}
	defer func() { _ = tmp.Remove() }()
	index, err := snapshotDiffIndex(ctx, cwd, tmp)
	if err != nil {
		return nil, fmt.Errorf("读取 Git 索引快照: %w", err)
	}
	stdout, run := s.runGit(ctx, cwd, []string{"GIT_INDEX_FILE=" + index}, "update-index", "--really-refresh")
	if run.ctxErr != nil {
		return nil, problemf(ErrTimeout, "Git 读取取消或超时")
	}
	if run.err != nil && strings.TrimSpace(run.stderr) != "" {
		return nil, problemf(ErrInternal, "无法核对 assume-unchanged 文件: %s", firstGitLine(redactLine(run.stderr)))
	}
	report := "\n" + stdout.String()
	var modified []string
	for _, path := range flagged {
		if !strings.Contains(report, "\n"+path+": needs update\n") {
			continue
		}
		if _, err := os.Lstat(filepath.Join(cwd, filepath.FromSlash(path))); err == nil {
			modified = append(modified, path)
		}
	}
	return modified, nil
}

// untrackedInTheWay lists untracked and ignored paths that checking out the
// target would replace.
func (s *Service) untrackedInTheWay(ctx context.Context, cwd string, diff targetDiff, overview StagingOverview) ([]string, error) {
	ignoreCase, _, err := s.configValue(ctx, cwd, "core.ignorecase")
	if err != nil {
		return nil, err
	}
	guard := pathGuard{ctx: ctx, cwd: cwd, fold: ignoreCase == "true", tracked: map[string]bool{}, dirs: map[string]bool{}}
	for path := range diff.outgoing {
		guard.tracked[guard.key(path)] = true
	}
	var found []string
	seen := make(map[string]bool)
	check := func(path string, gitlink bool) error {
		blocking, err := guard.blocking(path, gitlink)
		if err == nil && blocking != "" && !seen[blocking] {
			seen[blocking] = true
			found = append(found, blocking)
		}
		return err
	}
	for path, mode := range diff.incoming {
		if err := check(path, mode == gitlinkMode); err != nil {
			return nil, err
		}
	}
	// A tracked file missing on disk is written back; something untracked
	// may have taken its place.
	for _, entry := range overview.Unstaged {
		if entry.Status == "D" && !diff.outgoing[entry.Path] {
			if err := check(entry.Path, entry.Identity.BaseMode == gitlinkMode); err != nil {
				return nil, err
			}
		}
	}
	return found, nil
}

// pathGuard finds what already occupies a path Git is about to write.
type pathGuard struct {
	ctx     context.Context
	cwd     string
	fold    bool
	tracked map[string]bool
	dirs    map[string]bool // parents already known to be directories
}

func (g *pathGuard) key(path string) string {
	if g.fold {
		return strings.ToLower(path)
	}
	return path
}

func (g *pathGuard) lstat(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(filepath.Join(g.cwd, filepath.FromSlash(path)))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	return info, err
}

// blocking names the untracked path that writing path would replace, "" for
// none.
func (g *pathGuard) blocking(path string, gitlink bool) (string, error) {
	for i := strings.IndexByte(path, '/'); i >= 0; {
		parent := path[:i]
		if !g.dirs[parent] {
			info, err := g.lstat(parent)
			if err != nil || info == nil {
				return "", err
			}
			if !info.IsDir() {
				if g.tracked[g.key(parent)] {
					return "", nil
				}
				return parent, nil
			}
			g.dirs[parent] = true
		}
		next := strings.IndexByte(path[i+1:], '/')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	info, err := g.lstat(path)
	switch {
	case err != nil || info == nil:
		return "", err
	case !info.IsDir():
		if g.tracked[g.key(path)] {
			return "", nil
		}
		return path, nil
	case gitlink:
		return "", nil
	default:
		return g.untrackedBelow(path)
	}
}

func (g *pathGuard) untrackedBelow(dir string) (string, error) {
	found, entries := "", 0
	err := filepath.WalkDir(filepath.Join(g.cwd, filepath.FromSlash(dir)), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := g.ctx.Err(); err != nil {
			return err
		}
		if entries++; entries > maxGuardedDirEntries {
			found = dir
			return fs.SkipAll
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(g.cwd, name)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !g.tracked[g.key(rel)] {
			found = rel
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}
