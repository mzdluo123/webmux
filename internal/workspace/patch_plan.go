package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/worktreefs"
)

const (
	// MaxPatchBytes bounds an imported, exported or shelved patch.
	MaxPatchBytes = 4 << 20
	// MaxPatchFiles bounds the paths one patch or shelf entry touches.
	MaxPatchFiles = 200

	maxPatchFileBytes  = 16 << 20
	maxPatchTotalBytes = 64 << 20
)

// Blocker codes of patch and shelf previews, besides the shared ones.
const (
	issuePatchUnsafePath = "unsafe_path"
	issuePatchConflict   = "patch_conflict"
	issuePatchTooLarge   = "patch_too_large"
	issuePatchFilter     = "managed_filter"
	issuePatchEOL        = "eol_not_reproducible"
	issuePatchSubmodule  = "unsupported_submodule"
	issuePatchIndex      = "index_mismatch"
	issuePatchSymlink    = "symlink"
	issuePatchEmpty      = "empty_patch"
	issuePatchOccupied   = "path_occupied"
)

// PatchFile is one path a patch changes. Renames appear as a deletion plus an
// addition. Modes are Git modes, empty for the missing side.
type PatchFile struct {
	Path      string
	Status    string
	OldMode   string
	NewMode   string
	Binary    bool
	Additions int
	Deletions int
}

// patchSide is one side of a path: what is or will be on disk and the blob
// Git records for it. An empty mode means the path does not exist.
type patchSide struct {
	mode string
	oid  string
	raw  []byte
	sum  string
	perm os.FileMode
}

func (p patchSide) exists() bool { return p.mode != "" }

func (p patchSide) expect() worktreefs.Expect {
	return worktreefs.Expect{Exists: p.exists(), Symlink: p.mode == "120000", SHA256: p.sum}
}

// patchTransition moves one path from its verified state to the next one.
type patchTransition struct {
	path string
	from patchSide
	to   patchSide
}

// patchPlan is everything a preview shows and an execution performs.
type patchPlan struct {
	patch       []byte
	files       []PatchFile
	transitions []patchTransition
	blockers    []Issue
	warnings    []Issue
}

// fingerprint covers the patch and both sides of every path, so an execution
// can prove it is about to do what the preview showed.
func (p patchPlan) fingerprint() string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%d\x00", digestHex(p.patch), len(p.transitions))
	for _, t := range p.transitions {
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00",
			t.path, t.from.mode, t.from.sum, t.from.oid, t.to.mode, t.to.sum, t.to.oid)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func digestHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// patchPathIssue refuses paths that would leave the worktree, reach Git
// metadata or cannot be carried in JSON unchanged.
func patchPathIssue(path string) *Issue {
	clean, err := validateRepoRelPath(path)
	unsafe := err != nil || clean != path || !utf8.ValidString(path) || strings.ContainsRune(path, '\\')
	for _, segment := range strings.Split(path, "/") {
		unsafe = unsafe || strings.EqualFold(segment, ".git")
	}
	if !unsafe {
		return nil
	}
	return &Issue{Code: issuePatchUnsafePath, Path: path, Message: fmt.Sprintf("路径 %q 不是工作树内的安全相对路径", path)}
}

// patchReader reads the current side of paths within one memory budget.
type patchReader struct {
	root      string
	scratch   *patchScratch
	remaining int64
}

func newPatchReader(root string, scratch *patchScratch) *patchReader {
	return &patchReader{root: root, scratch: scratch, remaining: maxPatchTotalBytes}
}

// read returns the state on disk. A state that patches cannot carry is
// reported as an issue instead of an error so a preview can list all of them.
func (r *patchReader) read(ctx context.Context, path, indexMode string) (patchSide, *Issue, error) {
	snapshot, err := worktreefs.ReadEntry(r.root, path, min(maxPatchFileBytes, r.remaining))
	if err != nil {
		issue := patchReadIssue(path, err)
		if issue == nil {
			return patchSide{}, nil, problemf(ErrUnavailable, "无法读取 %s: %v", path, err)
		}
		return patchSide{}, issue, nil
	}
	if !snapshot.Exists {
		return patchSide{}, nil, nil
	}
	r.remaining -= int64(len(snapshot.Content))
	side := patchSide{mode: "100644", raw: snapshot.Content, sum: snapshot.SHA256(), perm: snapshot.Perm}
	switch {
	case snapshot.Symlink:
		side.mode = "120000"
	case !r.scratch.trustMode:
		if isRegularGitMode(indexMode) {
			side.mode = indexMode
		}
	case snapshot.Perm&0o111 != 0:
		side.mode = "100755"
	}
	if r.scratch.filtered[path] && side.mode != "120000" {
		return side, filterIssue(path), nil
	}
	side.oid, err = r.scratch.store(ctx, path, side.mode, side.raw)
	return side, nil, err
}

// reproducible reports whether checking the recorded blob out again gives the
// exact bytes now on disk.
func (r *patchReader) reproducible(ctx context.Context, path string, side patchSide) (bool, error) {
	if !side.exists() || side.mode == "120000" || !r.scratch.converted[path] {
		return true, nil
	}
	raw, err := r.scratch.checkout(ctx, path, side.mode, side.oid)
	return bytes.Equal(raw, side.raw), err
}

// blob loads the side a recorded blob will have on disk.
func (r *patchReader) blob(ctx context.Context, path, mode, oid string) (patchSide, *Issue, error) {
	if mode == "" {
		return patchSide{}, nil, nil
	}
	if mode == "160000" {
		return patchSide{}, submoduleIssue(path), nil
	}
	if r.scratch.filtered[path] && mode != "120000" {
		return patchSide{}, filterIssue(path), nil
	}
	raw, err := r.scratch.checkout(ctx, path, mode, oid)
	if err != nil {
		return patchSide{}, nil, err
	}
	if int64(len(raw)) > min(maxPatchFileBytes, r.remaining) {
		return patchSide{}, tooLargeIssue(path), nil
	}
	r.remaining -= int64(len(raw))
	return patchSide{mode: mode, oid: oid, raw: raw, sum: digestHex(raw)}, nil, nil
}

func patchReadIssue(path string, err error) *Issue {
	switch {
	case errors.Is(err, worktreefs.ErrTooLarge):
		return tooLargeIssue(path)
	case errors.Is(err, worktreefs.ErrInvalid):
		return &Issue{Code: issuePatchUnsafePath, Path: path, Message: fmt.Sprintf("路径 %q 不是工作树内的安全相对路径", path)}
	case errors.Is(err, worktreefs.ErrSymlink):
		return &Issue{Code: issuePatchUnsafePath, Path: path, Message: fmt.Sprintf("%s 的上级目录是符号链接、普通文件或嵌套仓库，不会写入", path)}
	case errors.Is(err, worktreefs.ErrOccupied):
		return &Issue{Code: issuePatchOccupied, Path: path, Message: fmt.Sprintf("%s 处是目录、子模块或特殊文件，无法作为普通文件处理", path)}
	}
	return nil
}

func tooLargeIssue(path string) *Issue {
	return &Issue{Code: issuePatchTooLarge, Path: path, Message: fmt.Sprintf(
		"%s 超出大小上限（单个文件 %d MiB，合计 %d MiB）", path, maxPatchFileBytes>>20, maxPatchTotalBytes>>20)}
}

func filterIssue(path string) *Issue {
	return &Issue{Code: issuePatchFilter, Path: path, Message: fmt.Sprintf(
		"%s 由 Git 过滤器或工作树编码管理（例如 Git LFS），补丁无法原样还原其内容", path)}
}

func submoduleIssue(path string) *Issue {
	return &Issue{Code: issuePatchSubmodule, Path: path, Message: fmt.Sprintf("%s 是子模块或嵌套 Git 仓库，不支持此操作", path)}
}

// applyOptions distinguish importing a patch from taking a shelf entry back.
type applyOptions struct {
	updateIndex bool
	perms       map[string]os.FileMode
}

// planPatchApply computes the result of applying patch to the worktree
// without writing anything. Git applies it to a scratch index holding the
// current content, and must also accept it against the worktree itself.
func (s *Service) planPatchApply(ctx context.Context, loc WorktreeLocation, patch []byte, opts applyOptions) (patchPlan, error) {
	plan := patchPlan{patch: patch}
	written, err := s.patchNumstat(ctx, loc.Path, patch, false)
	if err != nil {
		return plan, err
	}
	read, err := s.patchNumstat(ctx, loc.Path, patch, true)
	if err != nil {
		return plan, err
	}
	for path := range read {
		if _, ok := written[path]; !ok {
			written[path] = patchNumstat{}
		}
	}
	paths := make([]string, 0, len(written))
	for path := range written {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	if len(paths) > MaxPatchFiles {
		return plan, problemf(ErrTooLarge, "补丁涉及 %d 个文件，单次最多处理 %d 个", len(paths), MaxPatchFiles)
	}
	for _, path := range paths {
		stat := written[path]
		plan.files = append(plan.files, PatchFile{Path: path, Binary: stat.binary, Additions: stat.additions, Deletions: stat.deletions})
		if issue := patchPathIssue(path); issue != nil {
			plan.blockers = append(plan.blockers, *issue)
		}
	}
	if len(plan.blockers) > 0 {
		return plan, nil
	}

	scratch, err := s.newPatchScratch(ctx, loc, paths)
	if err != nil {
		return plan, err
	}
	defer scratch.close()
	index, err := s.indexEntries(ctx, loc.Path, paths)
	if err != nil {
		return plan, err
	}
	reader := newPatchReader(loc.Path, scratch)
	current := make(map[string]patchSide, len(paths))
	var leaves []stagedLeaf
	for _, path := range paths {
		entry := index[path]
		if entry.conflicted {
			plan.blockers = append(plan.blockers, Issue{Code: "conflicted", Path: path, Message: fmt.Sprintf("%s 存在未解决的合并冲突", path)})
			continue
		}
		side, issue, err := reader.read(ctx, path, entry.mode)
		if err != nil {
			return plan, err
		}
		if issue == nil && entry.mode == "160000" {
			issue = submoduleIssue(path)
		}
		if issue != nil {
			plan.blockers = append(plan.blockers, *issue)
			continue
		}
		same, err := reader.reproducible(ctx, path, side)
		if err != nil {
			return plan, err
		}
		if !same {
			plan.blockers = append(plan.blockers, Issue{Code: issuePatchEOL, Path: path, Message: fmt.Sprintf("%s 的行尾或关键字转换不可逆，应用补丁会改写未涉及的行", path)})
			continue
		}
		if opts.updateIndex && (entry.mode != side.mode || entry.oid != side.oid) {
			plan.blockers = append(plan.blockers, Issue{Code: issuePatchIndex, Path: path, Message: fmt.Sprintf("%s 的暂存区与工作树不一致，无法同时更新暂存区", path)})
		}
		current[path] = side
		if side.exists() {
			leaves = append(leaves, stagedLeaf{path: path, mode: side.mode, oid: side.oid})
		}
	}
	if len(plan.blockers) > 0 {
		return plan, nil
	}

	before, err := scratch.writeTree(ctx, leaves)
	if err != nil {
		return plan, err
	}
	after, reason, err := scratch.apply(ctx, before, patch)
	if err != nil {
		return plan, err
	}
	if reason == "" {
		reason, err = s.checkPatch(ctx, loc.Path, patch, false)
		if err != nil {
			return plan, err
		}
	}
	if reason != "" {
		message := "补丁与当前工作树内容不匹配：" + reason
		if reversed, err := s.checkPatch(ctx, loc.Path, patch, true); err != nil {
			return plan, err
		} else if reversed == "" {
			message = "工作树中已经包含补丁的全部修改"
		}
		plan.blockers = append(plan.blockers, Issue{Code: issuePatchConflict, Message: message})
		return plan, nil
	}
	changes, err := scratch.changes(ctx, before.oid, after)
	if err != nil {
		return plan, err
	}
	if len(changes) == 0 {
		plan.blockers = append(plan.blockers, Issue{Code: issuePatchEmpty, Message: "补丁不会改变任何文件"})
		return plan, nil
	}
	files := make([]PatchFile, 0, len(changes))
	for _, change := range changes {
		from, known := current[change.path]
		if !known {
			return plan, problemf(ErrInvalid, "补丁改动了未声明的路径 %s", change.path)
		}
		to, issue, err := reader.blob(ctx, change.path, change.newMode, change.newOID)
		if err != nil {
			return plan, err
		}
		if issue != nil {
			plan.blockers = append(plan.blockers, *issue)
			continue
		}
		if !from.exists() {
			to.perm = opts.perms[change.path]
		}
		if to.mode == "120000" {
			plan.warnings = append(plan.warnings, Issue{Code: issuePatchSymlink, Path: change.path, Message: fmt.Sprintf("%s 会成为指向 %q 的符号链接", change.path, to.raw)})
		}
		stat := written[change.path]
		files = append(files, PatchFile{
			Path: change.path, Status: change.status, OldMode: change.oldMode, NewMode: change.newMode,
			Binary: stat.binary, Additions: stat.additions, Deletions: stat.deletions,
		})
		plan.transitions = append(plan.transitions, patchTransition{path: change.path, from: from, to: to})
	}
	plan.files = files
	return plan, nil
}

// checkPatch asks Git whether the patch matches the files on disk.
func (s *Service) checkPatch(ctx context.Context, cwd string, patch []byte, reverse bool) (string, error) {
	args := append(append([]string{}, scratchConfig...), "apply", "--check", "--binary")
	if reverse {
		args = append(args, "--reverse")
	}
	_, stderr, err := s.gitInputOutput(ctx, cwd, bytes.NewReader(patch), nil, append(args, "-")...)
	if err == nil {
		return "", nil
	}
	if errorKind(err) == ErrInternal {
		return firstNonEmpty(patchComplaint(stderr), "Git 拒绝了补丁"), nil
	}
	return "", err
}

type indexEntry struct {
	mode       string
	oid        string
	conflicted bool
}

// indexEntries reads the real index entries of paths; missing ones are absent
// from the result.
func (s *Service) indexEntries(ctx context.Context, cwd string, paths []string) (map[string]indexEntry, error) {
	out, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, append([]string{"ls-files", "--stage", "-z", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	entries := make(map[string]indexEntry, len(paths))
	for _, record := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		meta, path, ok := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || !slices.Contains(paths, path) {
			continue
		}
		entries[path] = indexEntry{mode: fields[0], oid: fields[1], conflicted: fields[2] != "0"}
	}
	return entries, nil
}
