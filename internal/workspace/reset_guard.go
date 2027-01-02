package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	guard, err := s.newPathGuard(ctx, cwd, diff)
	if err != nil {
		return err
	}
	hidden, err := s.readHiddenChanges(ctx, cwd, state.mode, diff, guard)
	if err != nil {
		return err
	}
	state.blockers = append(state.blockers, hidden.issues("重置")...)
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
	inTheWay, err := untrackedInTheWay(guard, diff, overview, hidden.replaced)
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

// hiddenChanges are changes an index flag keeps out of every status and
// snapshot command.
type hiddenChanges struct {
	assumed []string // modified files marked assume-unchanged
	skipped []string // modified files marked skip-worktree
	// replaced are files standing where a skip-worktree entry has a parent
	// directory.
	replaced []string
}

func (h hiddenChanges) issues(action string) []Issue {
	var issues []Issue
	if len(h.assumed) > 0 {
		issues = append(issues, Issue{Code: "hidden_changes", Message: "以下文件标记为 assume-unchanged 且含有 Git 状态不显示的本地修改，" + action + "会覆盖或拒绝处理它们：" + listPaths(h.assumed) + "；请先用 git update-index --no-assume-unchanged 取消标记"})
	}
	if len(h.skipped) > 0 {
		issues = append(issues, Issue{Code: "hidden_changes", Message: "以下文件标记为 skip-worktree 且含有 Git 状态不显示的本地修改，" + action + "会覆盖或拒绝处理它们：" + listPaths(h.skipped) + "；请先用 git update-index --no-skip-worktree 取消标记"})
	}
	return issues
}

// readHiddenChanges finds the hidden changes a mixed or hard reset would
// overwrite or be refused for. Skip-worktree entries missing on disk are what
// a sparse checkout looks like and never count.
func (s *Service) readHiddenChanges(ctx context.Context, cwd, mode string, diff targetDiff, guard *pathGuard) (hiddenChanges, error) {
	var hidden hiddenChanges
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, "ls-files", "-v", "-z")
	if err != nil {
		return hidden, err
	}
	sparse, sparseSet, err := s.configValue(ctx, cwd, "core.sparseCheckout")
	if err != nil {
		return hidden, err
	}
	// With sparse checkout on, a hard reset applies the patterns again and
	// writes entries that no longer match their flag, whatever the target.
	sparseOn := sparseSet && !slices.Contains([]string{"false", "no", "off", "0"}, strings.ToLower(sparse))

	for record := range bytes.SplitSeq(data, []byte{0}) {
		if len(record) <= 2 {
			continue
		}
		path := string(record[2:])
		switch tag := record[0]; {
		case tag == 'S' || tag == 's':
			if !diff.differs(path) && (mode != ResetHard || !sparseOn) {
				continue // Git keeps the file as it is.
			}
			parentFile, info, err := guard.locate(path)
			switch {
			case err != nil:
				return hidden, err
			case parentFile != "":
				hidden.replaced = append(hidden.replaced, parentFile)
			case info != nil:
				hidden.skipped = append(hidden.skipped, path)
			}
		case tag >= 'a' && tag <= 'z':
			// Git refuses only what the target changes; a hard reset
			// overwrites the rest.
			if mode == ResetHard || diff.differs(path) {
				hidden.assumed = append(hidden.assumed, path)
			}
		}
	}
	if len(hidden.assumed) == 0 && len(hidden.skipped) == 0 {
		return hidden, nil
	}

	unmodified, err := s.unmodifiedIgnoringFlags(ctx, cwd, hidden.skipped)
	if err != nil {
		return hidden, err
	}
	hidden.assumed = slices.DeleteFunc(hidden.assumed, unmodified)
	hidden.skipped = slices.DeleteFunc(hidden.skipped, unmodified)
	return hidden, nil
}

// unmodifiedIgnoringFlags compares files with a private copy of the index
// whose assume-unchanged flags are ignored and whose skip-worktree flag is
// cleared on skipped. Files missing on disk count as unmodified.
func (s *Service) unmodifiedIgnoringFlags(ctx context.Context, cwd string, skipped []string) (func(path string) bool, error) {
	tmp, err := pathutil.MakeTemporaryDirectory("", "webmux-index-")
	if err != nil {
		return nil, fmt.Errorf("创建 Git 索引临时目录: %w", err)
	}
	defer func() { _ = tmp.Remove() }()
	index, err := snapshotDiffIndex(ctx, cwd, tmp)
	if err != nil {
		return nil, fmt.Errorf("读取 Git 索引快照: %w", err)
	}
	env := []string{"GIT_INDEX_FILE=" + index}
	if len(skipped) > 0 {
		paths := strings.NewReader(strings.Join(skipped, "\x00") + "\x00")
		if _, _, err := s.gitInputOutput(ctx, cwd, paths, env, "update-index", "--no-skip-worktree", "-z", "--stdin"); err != nil {
			return nil, err
		}
	}
	stdout, run := s.runGit(ctx, cwd, env, "update-index", "--really-refresh")
	if run.ctxErr != nil {
		return nil, problemf(ErrTimeout, "Git 读取取消或超时")
	}
	if run.err != nil && strings.TrimSpace(run.stderr) != "" {
		return nil, problemf(ErrInternal, "无法核对隐藏的本地修改: %s", firstGitLine(redactLine(run.stderr)))
	}
	report := "\n" + stdout.String()
	return func(path string) bool {
		if !strings.Contains(report, "\n"+path+": needs update\n") {
			return true
		}
		_, err := os.Lstat(filepath.Join(cwd, filepath.FromSlash(path)))
		return err != nil
	}, nil
}

// untrackedInTheWay lists untracked and ignored paths that checking out the
// target would replace, including the replaced parents already found.
func untrackedInTheWay(guard *pathGuard, diff targetDiff, overview StagingOverview, replaced []string) ([]string, error) {
	var found []string
	seen := make(map[string]bool)
	add := func(path string) {
		if path != "" && !seen[path] {
			seen[path] = true
			found = append(found, path)
		}
	}
	for _, path := range replaced {
		add(path)
	}
	for path, mode := range diff.incoming {
		blocking, err := guard.blocking(path, mode == gitlinkMode)
		if err != nil {
			return nil, err
		}
		add(blocking)
	}
	// A tracked file missing on disk is written back; something untracked
	// may have taken its place.
	for _, entry := range overview.Unstaged {
		if entry.Status != "D" || diff.outgoing[entry.Path] {
			continue
		}
		blocking, err := guard.blocking(entry.Path, entry.Identity.BaseMode == gitlinkMode)
		if err != nil {
			return nil, err
		}
		add(blocking)
	}
	return found, nil
}

// pathGuard finds what already occupies a path Git is about to write.
type pathGuard struct {
	ctx     context.Context
	cwd     string
	fold    bool
	tracked map[string]bool
	dirs    map[string]bool // parents known to be directories
	missing map[string]bool // parents known not to exist
}

func (s *Service) newPathGuard(ctx context.Context, cwd string, diff targetDiff) (*pathGuard, error) {
	ignoreCase, _, err := s.configValue(ctx, cwd, "core.ignorecase")
	if err != nil {
		return nil, err
	}
	guard := &pathGuard{
		ctx: ctx, cwd: cwd, fold: ignoreCase == "true",
		tracked: map[string]bool{}, dirs: map[string]bool{}, missing: map[string]bool{},
	}
	for path := range diff.outgoing {
		guard.tracked[guard.key(path)] = true
	}
	return guard, nil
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

// locate finds what is at path: the first parent that is not a directory, or
// the entry itself, nil when absent.
func (g *pathGuard) locate(path string) (parentFile string, info fs.FileInfo, err error) {
	for i := strings.IndexByte(path, '/'); i >= 0; {
		parent := path[:i]
		if g.missing[parent] {
			return "", nil, nil
		}
		if !g.dirs[parent] {
			info, err := g.lstat(parent)
			switch {
			case err != nil:
				return "", nil, err
			case info == nil:
				g.missing[parent] = true
				return "", nil, nil
			case !info.IsDir():
				return parent, nil, nil
			}
			g.dirs[parent] = true
		}
		next := strings.IndexByte(path[i+1:], '/')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	info, err = g.lstat(path)
	return "", info, err
}

// blocking names the untracked path that writing path would replace, "" for
// none.
func (g *pathGuard) blocking(path string, gitlink bool) (string, error) {
	parentFile, info, err := g.locate(path)
	if err != nil {
		return "", err
	}
	occupant := path
	switch {
	case parentFile != "":
		occupant = parentFile
	case info == nil || info.IsDir() && gitlink:
		return "", nil
	case info.IsDir():
		return g.untrackedBelow(path)
	}
	if g.tracked[g.key(occupant)] {
		return "", nil
	}
	return occupant, nil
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
