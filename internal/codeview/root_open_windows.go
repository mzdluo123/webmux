//go:build windows

package codeview

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

func displayPath(p string) string {
	if utf8.ValidString(p) {
		return p
	}
	return strconv.QuoteToASCII(p)
}

func fillFileID(_ *identity, _ os.FileInfo) {}

func filesystemRoot(cwd string) string {
	vol := filepath.VolumeName(cwd)
	if vol == "" {
		vol = filepath.VolumeName(os.TempDir())
	}
	if vol == "" {
		vol = "C:"
	}
	return vol + `\`
}

func rootBoundary(r *os.Root) bool {
	if _, err := r.Lstat(".git"); err == nil {
		return true
	}
	if _, err := r.Lstat("HEAD"); err == nil {
		if _, err2 := r.Lstat("objects"); err2 == nil {
			return true
		}
	}
	return false
}

func (b *binding) isGitDirPath(rel string) bool {
	full := filepath.Clean(filepath.Join(b.Root, filepath.FromSlash(rel)))
	lowerFull := strings.ToLower(full)
	for _, g := range b.gitDirs {
		cg := filepath.Clean(g)
		if strings.EqualFold(full, cg) || strings.HasPrefix(lowerFull, strings.ToLower(cg)+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (b *binding) checkGitDirPath(p string) error {
	if b.isGitDirPath(p) {
		return problemf(ErrInvalid, "Git 管理路径不可读取")
	}
	return nil
}

// dirListing holds a single pinned *os.Root and open directory handle for one
// directory() traversal so childBoundary and readlink never re-traverse paths.
type dirListing struct {
	root *os.Root
	f    *os.File
}

func (b *binding) openDir(p string) (*dirListing, error) {
	root, err := b.openRootDir(p)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return &dirListing{root: root, f: f}, nil
}

func (d *dirListing) ReadDir(n int) ([]os.DirEntry, error) {
	return d.f.ReadDir(n)
}

func (d *dirListing) childBoundary(name string) (bool, error) {
	info, err := d.root.Lstat(name)
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false, nil
	}
	child, err := d.root.OpenRoot(name)
	if err != nil {
		return false, err
	}
	defer func() { _ = child.Close() }()
	childStat, err := child.Stat(".")
	if err != nil || !os.SameFile(info, childStat) {
		return false, problemf(ErrConflict, "路径已改变，请刷新")
	}
	return rootBoundary(child), nil
}

func (d *dirListing) readlink(name string) (string, error) {
	return d.root.Readlink(name)
}

func (d *dirListing) Close() error {
	err1 := d.f.Close()
	err2 := d.root.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

// openRootDir opens directory p inside b.Root by stepping through pinned
// *os.Root handles, verifying root and segment identities against TOCTOU swaps
// and rejecting symlinks and nested Git boundaries.
func (b *binding) openRootDir(p string) (*os.Root, error) {
	if _, err := nodePath(nodeID(p)); err != nil {
		return nil, err
	}
	if err := b.checkGitDirPath(p); err != nil {
		return nil, err
	}
	rootInfo, err := os.Lstat(b.Root)
	if err != nil {
		return nil, err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() || !os.SameFile(rootInfo, b.identity) {
		return nil, problemf(ErrConflict, "浏览根已替换")
	}
	cur, err := os.OpenRoot(b.Root)
	if err != nil {
		return nil, err
	}
	openedRoot, err := cur.Stat(".")
	if err != nil || !os.SameFile(openedRoot, b.identity) {
		_ = cur.Close()
		return nil, problemf(ErrConflict, "浏览根已替换")
	}
	if p == "" {
		return cur, nil
	}
	parts := strings.Split(p, "/")
	for i, part := range parts {
		if i > 0 && b.Kind != RootFilesystem && rootBoundary(cur) {
			_ = cur.Close()
			return nil, problemf(ErrInvalid, "嵌套仓库边界不可遍历")
		}
		info, statErr := cur.Lstat(part)
		if statErr != nil {
			_ = cur.Close()
			if os.IsPermission(statErr) {
				return nil, problemf(ErrForbidden, "没有权限访问路径")
			}
			if errors.Is(statErr, os.ErrNotExist) {
				return nil, os.ErrNotExist
			}
			return nil, problemf(ErrInvalid, "路径不可安全读取: %v", statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			_ = cur.Close()
			return nil, problemf(ErrInvalid, "路径不是目录")
		}
		next, openErr := cur.OpenRoot(part)
		_ = cur.Close()
		if openErr != nil {
			if os.IsPermission(openErr) {
				return nil, problemf(ErrForbidden, "没有权限访问路径")
			}
			if errors.Is(openErr, os.ErrNotExist) {
				return nil, os.ErrNotExist
			}
			return nil, problemf(ErrInvalid, "路径不可安全读取: %v", openErr)
		}
		nextStat, nextErr := next.Stat(".")
		if nextErr != nil || !os.SameFile(info, nextStat) {
			_ = next.Close()
			return nil, problemf(ErrConflict, "路径已改变，请刷新")
		}
		cur = next
	}
	if b.Kind != RootFilesystem && rootBoundary(cur) {
		_ = cur.Close()
		return nil, problemf(ErrInvalid, "嵌套仓库边界不可遍历")
	}
	return cur, nil
}

func (b *binding) open(p string) (*os.File, error) {
	if p == "" {
		root, err := b.openRootDir("")
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		return root.Open(".")
	}
	parentRel := ""
	name := p
	if idx := strings.LastIndexByte(p, '/'); idx >= 0 {
		parentRel = p[:idx]
		name = p[idx+1:]
	}
	parent, err := b.openRootDir(parentRel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	info, err := parent.Lstat(name)
	if err != nil {
		if os.IsPermission(err) {
			return nil, problemf(ErrForbidden, "没有权限访问路径")
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, os.ErrNotExist
		}
		return nil, problemf(ErrInvalid, "路径不可安全读取: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
		return nil, problemf(ErrInvalid, "不支持读取特殊文件或链接")
	}
	if info.IsDir() && b.Kind != RootFilesystem {
		child, cErr := parent.OpenRoot(name)
		if cErr != nil {
			return nil, cErr
		}
		childStat, stErr := child.Stat(".")
		isBound := rootBoundary(child)
		_ = child.Close()
		if stErr != nil || !os.SameFile(info, childStat) {
			return nil, problemf(ErrConflict, "路径已改变，请刷新")
		}
		if isBound {
			return nil, problemf(ErrInvalid, "嵌套仓库边界不可遍历")
		}
	}
	f, err := parent.Open(name)
	if err != nil {
		if os.IsPermission(err) {
			return nil, problemf(ErrForbidden, "没有权限访问路径")
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, os.ErrNotExist
		}
		return nil, problemf(ErrInvalid, "路径不可安全读取: %v", err)
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		_ = f.Close()
		return nil, problemf(ErrConflict, "路径已改变，请刷新")
	}
	return f, nil
}
