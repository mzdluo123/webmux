package workspace

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rainchan/webmux/internal/pathutil"
)

// patchScratch is a private object directory plus throwaway indexes in which
// patches are produced and applied. The user's index, refs, stash and object
// database stay untouched, and unsaved file content leaves no Git objects.
type patchScratch struct {
	svc     *Service
	cwd     string
	dir     *pathutil.TemporaryDirectory
	env     []string
	indexes int
	// trustMode is false when core.fileMode tells Git to ignore the
	// executable bits on disk.
	trustMode bool
	autoCRLF  bool
	filtered  map[string]bool
	converted map[string]bool
}

// scratchTree is a tree object and the scratch index it was written from.
type scratchTree struct {
	oid   string
	index string
}

// treeChange is one record of a raw tree comparison without rename detection.
type treeChange struct {
	status  string
	oldMode string
	newMode string
	oldOID  string
	newOID  string
	path    string
}

type patchNumstat struct {
	additions int
	deletions int
	binary    bool
}

// scratchConfig overrides user configuration that would change patch content
// or fuzz matching, and keeps read-only plumbing from starting helpers.
var scratchConfig = []string{
	"-c", "core.fsmonitor=false",
	"-c", "core.safecrlf=false",
	"-c", "core.quotePath=false",
	"-c", "apply.whitespace=nowarn",
	"-c", "apply.ignoreWhitespace=no",
}

func (s *Service) newPatchScratch(ctx context.Context, loc WorktreeLocation, paths []string) (*patchScratch, error) {
	fileMode, set, err := s.configValue(ctx, loc.Path, "core.filemode")
	if err != nil {
		return nil, err
	}
	autoCRLF, _, err := s.configValue(ctx, loc.Path, "core.autocrlf")
	if err != nil {
		return nil, err
	}
	dir, err := gitTemporaryDirectory(loc.Path, "webmux-patch-")
	if err != nil {
		return nil, problemf(ErrUnavailable, "无法创建补丁临时目录: %v", err)
	}
	p := &patchScratch{
		svc:       s,
		cwd:       loc.Path,
		dir:       dir,
		trustMode: !set || isGitEnvBoolTrue(fileMode),
		autoCRLF:  isGitEnvBoolTrue(autoCRLF) || strings.EqualFold(autoCRLF, "input"),
		filtered:  make(map[string]bool),
		converted: make(map[string]bool),
	}
	objects := filepath.Join(dir.Path(), "objects")
	if err := os.Mkdir(objects, 0o700); err != nil {
		p.close()
		return nil, problemf(ErrUnavailable, "无法创建补丁临时目录: %v", err)
	}
	p.env = []string{
		"GIT_OBJECT_DIRECTORY=" + objects,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + alternateObjects(filepath.Join(loc.CommonDir, "objects")),
	}
	if err := p.classify(ctx, paths); err != nil {
		p.close()
		return nil, err
	}
	return p, nil
}

// alternateObjects quotes a path the way Git parses this variable, so a
// directory name containing the list separator stays one entry.
func alternateObjects(path string) string {
	if !strings.ContainsRune(path, os.PathListSeparator) && !strings.HasPrefix(path, `"`) {
		return path
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(path) + `"`
}

func (p *patchScratch) close() { _ = p.dir.Remove() }

func (p *patchScratch) git(ctx context.Context, index string, stdin []byte, args ...string) ([]byte, string, error) {
	env := p.env
	if index != "" {
		env = append(append([]string{}, env...), "GIT_INDEX_FILE="+index)
	}
	var input io.Reader
	if stdin != nil {
		input = bytes.NewReader(stdin)
	}
	return p.svc.gitInputOutput(ctx, p.cwd, input, env, append(append([]string{}, scratchConfig...), args...)...)
}

func (p *patchScratch) object(ctx context.Context, index string, stdin []byte, args ...string) (string, error) {
	out, _, err := p.git(ctx, index, stdin, args...)
	if err != nil {
		return "", err
	}
	oid := outputLine(out)
	if !isObjectID(oid) {
		return "", problemf(ErrInternal, "Git 返回了无效对象 ID")
	}
	return oid, nil
}

// classify records which paths run configured filters and which only have
// their line endings or $Id$ keywords converted between disk and blob.
func (p *patchScratch) classify(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	input := strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, err := ReadGitInput(ctx, p.cwd, maxWorkspaceGitOutput, input,
		"check-attr", "-z", "--stdin", "filter", "working-tree-encoding", "text", "crlf", "eol", "ident")
	if err != nil {
		return err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	noText := make(map[string]bool)
	for i := 0; i+2 < len(fields); i += 3 {
		path, attr, value := fields[i], fields[i+1], fields[i+2]
		active := value != "unspecified" && value != "unset"
		if (attr == "text" || attr == "crlf") && value == "unset" {
			noText[path] = true
		}
		switch {
		case !active:
		case attr == "filter" || attr == "working-tree-encoding":
			p.filtered[path] = true
		default:
			p.converted[path] = true
		}
	}
	if p.autoCRLF {
		for _, path := range paths {
			if !noText[path] {
				p.converted[path] = true
			}
		}
	}
	return nil
}

// store writes the blob Git would record for raw worktree bytes at path.
func (p *patchScratch) store(ctx context.Context, path, mode string, raw []byte) (string, error) {
	filter := "--no-filters"
	if mode != "120000" && p.converted[path] {
		filter = "--path=" + path
	}
	if raw == nil {
		raw = []byte{}
	}
	return p.object(ctx, "", raw, "hash-object", "-w", filter, "--stdin")
}

// checkout returns the bytes Git would write to disk for a blob at path.
func (p *patchScratch) checkout(ctx context.Context, path, mode, oid string) ([]byte, error) {
	args := []string{"cat-file", "blob", oid}
	if mode != "120000" && p.converted[path] {
		args = []string{"cat-file", "--filters", "--path=" + path, oid}
	}
	out, _, err := p.git(ctx, "", nil, args...)
	return out, err
}

func (p *patchScratch) writeTree(ctx context.Context, leaves []stagedLeaf) (scratchTree, error) {
	p.indexes++
	tree := scratchTree{index: filepath.Join(p.dir.Path(), "index-"+strconv.Itoa(p.indexes))}
	var input bytes.Buffer
	for _, leaf := range leaves {
		input.WriteString(leaf.mode + " " + leaf.oid + "\t" + leaf.path + "\x00")
	}
	if _, _, err := p.git(ctx, tree.index, input.Bytes(), "update-index", "-z", "--index-info"); err != nil {
		return scratchTree{}, err
	}
	oid, err := p.object(ctx, tree.index, nil, "write-tree")
	tree.oid = oid
	return tree, err
}

// diff renders the change between two trees as a patch git apply accepts.
func (p *patchScratch) diff(ctx context.Context, from, to string, renames bool) ([]byte, error) {
	rename := "--no-renames"
	if renames {
		rename = "--find-renames"
	}
	out, _, err := p.git(ctx, "", nil, "diff-tree", "-r", "-p", "--binary", "--full-index", rename,
		"--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/",
		"-U3", "--inter-hunk-context=0", from, to)
	return out, err
}

func (p *patchScratch) changes(ctx context.Context, from, to string) ([]treeChange, error) {
	out, _, err := p.git(ctx, "", nil, "diff-tree", "-r", "-z", "--raw", "--no-abbrev", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	var changes []treeChange
	records := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	for i := 0; i+1 < len(records); i += 2 {
		fields := strings.Fields(strings.TrimPrefix(records[i], ":"))
		if len(fields) != 5 {
			return nil, problemf(ErrInternal, "无法解析 Git 树差异")
		}
		changes = append(changes, treeChange{
			oldMode: normalizeGitMode(fields[0]),
			newMode: normalizeGitMode(fields[1]),
			oldOID:  normalizeGitOID(fields[2]),
			newOID:  normalizeGitOID(fields[3]),
			status:  fields[4],
			path:    records[i+1],
		})
	}
	return changes, nil
}

// apply runs the patch against a scratch index. A patch that does not match
// is not an error: reason then carries Git's explanation.
func (p *patchScratch) apply(ctx context.Context, tree scratchTree, patch []byte) (oid, reason string, err error) {
	_, stderr, err := p.git(ctx, tree.index, patch, "apply", "--cached", "--binary", "-")
	if err != nil {
		if errorKind(err) == ErrInternal {
			return "", firstNonEmpty(patchComplaint(stderr), "Git 拒绝了补丁"), nil
		}
		return "", "", err
	}
	oid, err = p.object(ctx, tree.index, nil, "write-tree")
	return oid, "", err
}

// numstat lists the paths a patch writes. Reversed, it lists the paths the
// patch reads, which adds the old names of renames and copies.
func (s *Service) patchNumstat(ctx context.Context, cwd string, patch []byte, reverse bool) (map[string]patchNumstat, error) {
	args := append(append([]string{}, scratchConfig...), "apply", "--numstat", "-z")
	if reverse {
		args = append(args, "--reverse")
	}
	out, stderr, err := s.gitInputOutput(ctx, cwd, bytes.NewReader(patch), nil, append(args, "-")...)
	if err != nil {
		if strings.Contains(stderr, "No valid patches in input") {
			return nil, problemf(ErrInvalid, "没有找到补丁内容，请选择 git diff 或 diff -u 生成的文件")
		}
		if errorKind(err) == ErrInternal {
			return nil, problemf(ErrInvalid, "无法解析补丁：%s", firstNonEmpty(patchComplaint(stderr), "没有有效的补丁内容"))
		}
		return nil, err
	}
	stats := make(map[string]patchNumstat)
	for _, record := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 {
			return nil, problemf(ErrInvalid, "无法解析补丁：没有有效的补丁内容")
		}
		stat := stats[fields[2]]
		if fields[0] == "-" {
			stat.binary = true
		} else {
			added, _ := strconv.Atoi(fields[0])
			deleted, _ := strconv.Atoi(fields[1])
			stat.additions += added
			stat.deletions += deleted
		}
		stats[fields[2]] = stat
	}
	return stats, nil
}

const maxPatchComplaintLines = 8

// patchComplaint keeps the lines in which git apply names paths and line
// numbers; it never prints patch content without --verbose.
func patchComplaint(stderr string) string {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		text, isError := strings.CutPrefix(strings.TrimSpace(line), "error: ")
		if !isError {
			text, isError = strings.CutPrefix(text, "fatal: ")
		}
		if isError && len(lines) < maxPatchComplaintLines {
			lines = append(lines, firstGitLine(redactLine(text)))
		}
	}
	return strings.Join(lines, "；")
}
