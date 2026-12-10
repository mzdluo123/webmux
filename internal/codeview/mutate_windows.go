//go:build windows

package codeview

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/pathutil"
	"golang.org/x/sys/windows"
)

const (
	MaxTransferEntries = 10000
	maxWalkEntries     = 100000
	MaxCopyNodes       = 100
)

const (
	ModeCopy = "copy"
	ModeMove = "move"
)

func writable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func fsError(op string, err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	switch {
	case errors.As(err, &e), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, os.ErrNotExist):
		return problemf(ErrNotFound, "%s失败：路径不存在", op)
	case errors.Is(err, os.ErrPermission), errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return problemf(ErrForbidden, "%s失败：没有权限", op)
	case errors.Is(err, windows.ERROR_WRITE_PROTECT):
		return problemf(ErrForbidden, "%s失败：只读文件系统", op)
	case errors.Is(err, windows.ERROR_NOT_SAME_DEVICE):
		return problemf(ErrConflict, "%s失败：不能跨文件系统移动", op)
	case errors.Is(err, os.ErrExist), errors.Is(err, windows.ERROR_DIR_NOT_EMPTY):
		return problemf(ErrConflict, "%s失败：目标已存在或目录非空", op)
	case errors.Is(err, windows.ERROR_DISK_FULL):
		return problemf(ErrUnavailable, "%s失败：磁盘空间不足", op)
	case errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE):
		return problemf(ErrInvalid, "%s失败：名称过长", op)
	}
	return &Error{kind: ErrInternal, message: op + "失败: " + err.Error()}
}

func isWindowsReservedName(name string) bool {
	stem := name
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	switch strings.ToUpper(stem) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func cleanName(name string) (string, error) {
	cleaned, err := pathutil.CleanName(name)
	if err != nil {
		return "", problemf(ErrInvalid, "名称无效")
	}
	if strings.ContainsAny(cleaned, `\:`) {
		return "", problemf(ErrInvalid, "名称无效")
	}
	trimmed := strings.TrimRight(cleaned, ". ")
	if trimmed == "" || trimmed != cleaned || strings.EqualFold(trimmed, ".git") || isWindowsReservedName(trimmed) {
		return "", problemf(ErrInvalid, "名称无效")
	}
	return cleaned, nil
}

func splitParent(p string) (parent, name string) {
	if idx := strings.LastIndexByte(p, '/'); idx >= 0 {
		return p[:idx], p[idx+1:]
	}
	return "", p
}

func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func (b *binding) node(p, kind string) Node {
	name := path.Base(p)
	if p == "" {
		name = filepath.Base(b.Root)
	}
	n := Node{ID: nodeID(p), Path: displayPath(p), Name: displayPath(name), Kind: kind, Referenceable: utf8.ValidString(p)}
	if kind == "file" {
		n.MediaType = nodeMediaType(name)
	}
	return n
}

func (b *binding) requireWrite() error {
	if !b.Write {
		return problemf(ErrForbidden, "浏览根不可写")
	}
	return nil
}

func reserve(want string, create func(string) error) (string, error) {
	for n := 1; n <= pathutil.MaxNameAttempts; n++ {
		candidate := pathutil.SuffixedName(want, n)
		if len(candidate) > pathutil.MaxNameBytes {
			return "", problemf(ErrInvalid, "名称过长")
		}
		err := create(candidate)
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", problemf(ErrConflict, "同名条目过多")
}

// placeNoOverwrite moves oldRel to newRel within root without overwriting an
// existing entry. For regular files it prefers atomic hard-link + remove so no
// TOCTOU overwrite window exists on NTFS.
func placeNoOverwrite(root *os.Root, oldRel, newRel string, isDir bool) error {
	if !isDir {
		if err := root.Link(oldRel, newRel); err == nil {
			if rmErr := root.Remove(oldRel); rmErr != nil {
				_ = root.Remove(newRel)
				return rmErr
			}
			return nil
		} else if errors.Is(err, os.ErrExist) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return os.ErrExist
		} else if !errors.Is(err, windows.ERROR_INVALID_FUNCTION) && !errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
			return err
		}
	}
	if _, err := root.Lstat(newRel); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return root.Rename(oldRel, newRel)
}

func statKind(parent *os.Root, name string, rootKind string) (string, os.FileInfo, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return "", nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "symlink", info, nil
	}
	if info.Mode().IsRegular() {
		return "file", info, nil
	}
	if info.IsDir() {
		if rootKind != RootFilesystem {
			child, cErr := parent.OpenRoot(name)
			if cErr != nil {
				return "", nil, cErr
			}
			childStat, stErr := child.Stat(".")
			bound := rootBoundary(child)
			_ = child.Close()
			if stErr != nil || !os.SameFile(info, childStat) {
				return "", nil, problemf(ErrConflict, "路径已改变，请刷新")
			}
			if bound {
				return "boundary", info, nil
			}
		}
		return "directory", info, nil
	}
	return "special", info, nil
}

func writableKind(kind string) error {
	switch kind {
	case "file", "directory":
		return nil
	case "boundary":
		return problemf(ErrInvalid, "嵌套仓库边界不可修改")
	case "symlink":
		return problemf(ErrInvalid, "符号链接只能删除")
	default:
		return problemf(ErrInvalid, "特殊文件不可修改")
	}
}

func (s *Service) Rename(ctx context.Context, id, cid, nid, name string) (Mutation, error) {
	return withRoot(ctx, s, id, cid, func(b *binding) (Mutation, error) {
		if err := b.requireWrite(); err != nil {
			return Mutation{}, err
		}
		p, err := nodePath(nid)
		if err != nil {
			return Mutation{}, err
		}
		if p == "" {
			return Mutation{}, problemf(ErrInvalid, "无法重命名根目录")
		}
		want, err := cleanName(name)
		if err != nil {
			return Mutation{}, err
		}
		parentRel, oldName := splitParent(p)
		parent, err := b.openRootDir(parentRel)
		if err != nil {
			return Mutation{}, fsError("重命名", err)
		}
		defer func() { _ = parent.Close() }()
		kind, _, err := statKind(parent, oldName, b.Kind)
		if err != nil {
			return Mutation{}, fsError("重命名", err)
		}
		if err := writableKind(kind); err != nil {
			return Mutation{}, err
		}
		if want == oldName {
			return Mutation{Nodes: []Node{b.node(p, kind)}}, nil
		}
		// Case-only rename on Windows NTFS updates the directory entry in place.
		if strings.EqualFold(want, oldName) {
			if err := parent.Rename(oldName, want); err != nil {
				return Mutation{}, fsError("重命名", err)
			}
			return Mutation{Nodes: []Node{b.node(joinRel(parentRel, want), kind)}}, nil
		}
		placed, err := reserve(want, func(c string) error {
			return placeNoOverwrite(parent, oldName, c, kind == "directory")
		})
		if err != nil {
			return Mutation{}, fsError("重命名", err)
		}
		return Mutation{Nodes: []Node{b.node(joinRel(parentRel, placed), kind)}}, nil
	})
}

func (s *Service) Mkdir(ctx context.Context, id, cid, nid, name string) (Mutation, error) {
	return withRoot(ctx, s, id, cid, func(b *binding) (Mutation, error) {
		if err := b.requireWrite(); err != nil {
			return Mutation{}, err
		}
		p, err := nodePath(nid)
		if err != nil {
			return Mutation{}, err
		}
		want, err := cleanName(name)
		if err != nil {
			return Mutation{}, err
		}
		dir, err := b.openRootDir(p)
		if err != nil {
			return Mutation{}, fsError("新建文件夹", err)
		}
		defer func() { _ = dir.Close() }()
		placed, err := reserve(want, func(c string) error { return dir.Mkdir(c, 0o755) })
		if err != nil {
			return Mutation{}, fsError("新建文件夹", err)
		}
		return Mutation{Nodes: []Node{b.node(joinRel(p, placed), "directory")}}, nil
	})
}

func (s *Service) Delete(ctx context.Context, id, cid, nid string, recursive bool) error {
	_, err := withRoot(ctx, s, id, cid, func(b *binding) (struct{}, error) {
		if err := b.requireWrite(); err != nil {
			return struct{}{}, err
		}
		p, err := nodePath(nid)
		if err != nil {
			return struct{}{}, err
		}
		if p == "" {
			return struct{}{}, problemf(ErrInvalid, "无法删除根目录")
		}
		parentRel, name := splitParent(p)
		parent, err := b.openRootDir(parentRel)
		if err != nil {
			return struct{}{}, fsError("删除", err)
		}
		defer func() { _ = parent.Close() }()
		kind, _, err := statKind(parent, name, b.Kind)
		if err != nil {
			return struct{}{}, fsError("删除", err)
		}
		if kind == "boundary" || kind == "special" {
			return struct{}{}, writableKind(kind)
		}
		if kind != "directory" || !recursive {
			rmErr := parent.Remove(name)
			if rmErr != nil && kind == "directory" && errors.Is(rmErr, windows.ERROR_DIR_NOT_EMPTY) {
				return struct{}{}, problemf(ErrConflict, "目录非空，需要确认递归删除")
			}
			return struct{}{}, fsError("删除", rmErr)
		}
		count := 0
		if err := scanDeleteTree(ctx, parent, name, b.Kind, &count); err != nil {
			return struct{}{}, fsError("删除", err)
		}
		if err := removeTreeInRoot(ctx, parent, name, b.Kind); err != nil {
			return struct{}{}, fsError("删除", err)
		}
		return struct{}{}, nil
	})
	return err
}

func scanDeleteTree(ctx context.Context, parent *os.Root, name, rootKind string, count *int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sub, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() { _ = sub.Close() }()
	f, err := sub.Open(".")
	if err != nil {
		return err
	}
	entries, readErr := f.ReadDir(-1)
	_ = f.Close()
	if readErr != nil {
		return readErr
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.EqualFold(entry.Name(), ".git") {
			return problemf(ErrInvalid, "路径越界或 Git 内部路径")
		}
		*count++
		if *count > maxWalkEntries {
			return problemf(ErrTooLarge, "删除条目数量超过上限")
		}
		kind, _, err := statKind(sub, entry.Name(), rootKind)
		if err != nil {
			return err
		}
		if kind == "boundary" {
			return problemf(ErrInvalid, "嵌套仓库边界不可修改")
		}
		if kind == "directory" {
			if err := scanDeleteTree(ctx, sub, entry.Name(), rootKind, count); err != nil {
				return err
			}
		}
	}
	return nil
}

func removeTreeInRoot(ctx context.Context, parent *os.Root, name, rootKind string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sub, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	f, err := sub.Open(".")
	if err != nil {
		_ = sub.Close()
		return err
	}
	entries, readErr := f.ReadDir(-1)
	_ = f.Close()
	if readErr != nil {
		_ = sub.Close()
		return readErr
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			_ = sub.Close()
			return err
		}
		if strings.EqualFold(entry.Name(), ".git") {
			_ = sub.Close()
			return problemf(ErrInvalid, "路径越界或 Git 内部路径")
		}
		kind, _, err := statKind(sub, entry.Name(), rootKind)
		if err != nil {
			_ = sub.Close()
			return err
		}
		if kind == "boundary" {
			_ = sub.Close()
			return problemf(ErrInvalid, "嵌套仓库边界不可修改")
		}
		if kind == "directory" {
			if err := removeTreeInRoot(ctx, sub, entry.Name(), rootKind); err != nil {
				_ = sub.Close()
				return err
			}
		} else {
			if err := sub.Remove(entry.Name()); err != nil {
				_ = sub.Close()
				return err
			}
		}
	}
	_ = sub.Close()
	return parent.Remove(name)
}
