//go:build windows

package codeview

import (
	"context"
	"io"
	"os"
	"strings"
)

func isSelfOrDescendantWin(dstRel, srcRel string) bool {
	if strings.EqualFold(dstRel, srcRel) {
		return true
	}
	return strings.HasPrefix(strings.ToLower(dstRel), strings.ToLower(srcRel)+"/")
}

func (s *Service) Copy(ctx context.Context, id, cid string, nids []string, target, mode string) (Mutation, error) {
	if mode != ModeCopy && mode != ModeMove {
		return Mutation{}, problemf(ErrInvalid, "无效的传输模式")
	}
	if len(nids) == 0 || len(nids) > MaxCopyNodes {
		return Mutation{}, problemf(ErrInvalid, "节点数量超出限制")
	}
	op := "复制"
	if mode == ModeMove {
		op = "移动"
	}
	return withRoot(ctx, s, id, cid, func(b *binding) (Mutation, error) {
		if err := b.requireWrite(); err != nil {
			return Mutation{}, err
		}
		dstRel, err := nodePath(target)
		if err != nil {
			return Mutation{}, err
		}
		dstRoot, err := b.openRootDir(dstRel)
		if err != nil {
			return Mutation{}, fsError(op, err)
		}
		defer func() { _ = dstRoot.Close() }()
		var baseRoot *os.Root
		if mode == ModeMove {
			baseRoot, err = b.openRootDir("")
			if err != nil {
				return Mutation{}, fsError(op, err)
			}
			defer func() { _ = baseRoot.Close() }()
		}
		budget := int64(MaxDownloadBytes)
		entries := 0
		nodes := make([]Node, 0, len(nids))
		for _, nid := range nids {
			p, err := nodePath(nid)
			if err != nil || p == "" {
				return Mutation{}, problemf(ErrInvalid, "无效节点")
			}
			if isSelfOrDescendantWin(dstRel, p) {
				return Mutation{}, problemf(ErrInvalid, "不能移动到自身目录内")
			}
			srcParentRel, srcName := splitParent(p)
			srcRoot, err := b.openRootDir(srcParentRel)
			if err != nil {
				return Mutation{}, fsError(op, err)
			}
			kind, info, err := statKind(srcRoot, srcName, b.Kind)
			if err != nil {
				_ = srcRoot.Close()
				return Mutation{}, fsError(op, err)
			}
			if err := writableKind(kind); err != nil {
				_ = srcRoot.Close()
				return Mutation{}, err
			}
			if mode == ModeMove {
				_ = srcRoot.Close()
				if strings.EqualFold(srcParentRel, dstRel) {
					nodes = append(nodes, b.node(p, kind))
					continue
				}
				placed, mErr := reserve(srcName, func(c string) error {
					return placeNoOverwrite(baseRoot, p, joinRel(dstRel, c), kind == "directory")
				})
				if mErr != nil {
					return Mutation{}, fsError(op, mErr)
				}
				nodes = append(nodes, b.node(joinRel(dstRel, placed), kind))
				continue
			}
			preBudget := budget
			preEntries := entries
			if err := precheckCopyEntry(ctx, srcRoot, srcName, kind, info, b.Kind, &preBudget, &preEntries); err != nil {
				_ = srcRoot.Close()
				return Mutation{}, fsError(op, err)
			}
			placed, cErr := copyEntryBetweenRoots(ctx, srcRoot, srcName, kind, dstRoot, b.Kind, &budget, &entries)
			_ = srcRoot.Close()
			if cErr != nil {
				return Mutation{}, fsError(op, cErr)
			}
			nodes = append(nodes, b.node(joinRel(dstRel, placed), kind))
		}
		return Mutation{Nodes: nodes}, nil
	})
}

func precheckCopyEntry(ctx context.Context, src *os.Root, name, kind string, info os.FileInfo, rootKind string, budget *int64, entries *int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	*entries++
	if *entries > MaxTransferEntries {
		return problemf(ErrTooLarge, "复制条目数量超出上限")
	}
	switch kind {
	case "file":
		if info.Size() > *budget {
			return problemf(ErrTooLarge, "复制体积超出上限")
		}
		*budget -= info.Size()
		return nil
	case "directory":
		sub, err := src.OpenRoot(name)
		if err != nil {
			return err
		}
		defer func() { _ = sub.Close() }()
		f, err := sub.Open(".")
		if err != nil {
			return err
		}
		list, err := f.ReadDir(-1)
		_ = f.Close()
		if err != nil {
			return err
		}
		for _, entry := range list {
			if strings.EqualFold(entry.Name(), ".git") {
				continue
			}
			ck, ci, err := statKind(sub, entry.Name(), rootKind)
			if err != nil {
				return err
			}
			if ck == "boundary" || ck == "special" || ck == "symlink" {
				continue
			}
			if err := precheckCopyEntry(ctx, sub, entry.Name(), ck, ci, rootKind, budget, entries); err != nil {
				return err
			}
		}
		return nil
	default:
		return problemf(ErrInvalid, "不支持复制该条目类型")
	}
}

func copyEntryBetweenRoots(ctx context.Context, src *os.Root, name, kind string, dst *os.Root, rootKind string, budget *int64, entries *int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	*entries++
	if *entries > MaxTransferEntries {
		return "", problemf(ErrTooLarge, "复制条目数量超出上限")
	}
	switch kind {
	case "file":
		var out *os.File
		placed, err := reserve(name, func(c string) error {
			f, e := dst.OpenFile(c, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if e == nil {
				out = f
			}
			return e
		})
		if err != nil {
			return "", err
		}
		in, err := src.Open(name)
		if err != nil {
			_ = out.Close()
			_ = dst.Remove(placed)
			return "", err
		}
		inStat, stErr := in.Stat()
		if stErr != nil || !inStat.Mode().IsRegular() {
			_ = in.Close()
			_ = out.Close()
			_ = dst.Remove(placed)
			return "", problemf(ErrInvalid, "不支持复制该条目类型")
		}
		n, copyErr := io.Copy(out, contextReader{ctx, io.LimitReader(in, *budget+1)})
		_ = in.Close()
		closeErr := out.Close()
		if copyErr != nil {
			_ = dst.Remove(placed)
			return "", copyErr
		}
		if closeErr != nil {
			_ = dst.Remove(placed)
			return "", closeErr
		}
		if n > *budget {
			_ = dst.Remove(placed)
			return "", problemf(ErrTooLarge, "复制体积超出上限")
		}
		*budget -= n
		return placed, nil
	case "directory":
		placed, err := reserve(name, func(c string) error { return dst.Mkdir(c, 0o755) })
		if err != nil {
			return "", err
		}
		copyErr := copyDirContents(ctx, src, name, dst, placed, rootKind, budget, entries)
		if copyErr != nil {
			_ = removeTreeInRoot(context.Background(), dst, placed, rootKind)
			return "", copyErr
		}
		return placed, nil
	default:
		return "", problemf(ErrInvalid, "不支持复制该条目类型")
	}
}

func copyDirContents(ctx context.Context, src *os.Root, srcName string, dst *os.Root, dstName, rootKind string, budget *int64, entries *int) error {
	srcSub, err := src.OpenRoot(srcName)
	if err != nil {
		return err
	}
	defer func() { _ = srcSub.Close() }()
	dstSub, err := dst.OpenRoot(dstName)
	if err != nil {
		return err
	}
	defer func() { _ = dstSub.Close() }()
	f, err := srcSub.Open(".")
	if err != nil {
		return err
	}
	list, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return err
	}
	for _, entry := range list {
		if strings.EqualFold(entry.Name(), ".git") {
			continue
		}
		ck, _, err := statKind(srcSub, entry.Name(), rootKind)
		if err != nil {
			return err
		}
		if ck == "boundary" || ck == "special" || ck == "symlink" {
			continue
		}
		if _, err := copyEntryBetweenRoots(ctx, srcSub, entry.Name(), ck, dstSub, rootKind, budget, entries); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Usage(ctx context.Context, id, cid, nid string) (Usage, error) {
	return withRoot(ctx, s, id, cid, func(b *binding) (Usage, error) {
		if !b.Browse {
			return Usage{}, problemf(ErrReadOnly, "当前上下文没有可用工作树文件目录")
		}
		p, err := nodePath(nid)
		if err != nil {
			return Usage{}, err
		}
		root, err := b.openRootDir(p)
		if err != nil {
			return Usage{}, fsError("统计", err)
		}
		defer func() { _ = root.Close() }()
		var u Usage
		var walkUsage func(*os.Root) error
		walkUsage = func(r *os.Root) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			f, err := r.Open(".")
			if err != nil {
				return err
			}
			list, err := f.ReadDir(-1)
			_ = f.Close()
			if err != nil {
				return err
			}
			for _, e := range list {
				if strings.EqualFold(e.Name(), ".git") {
					continue
				}
				if u.Entries >= maxWalkEntries {
					u.Limited = true
					return nil
				}
				kind, info, err := statKind(r, e.Name(), b.Kind)
				if err != nil || kind == "boundary" || kind == "symlink" || kind == "special" {
					continue
				}
				u.Entries++
				if kind == "file" {
					u.Bytes += info.Size()
				} else if kind == "directory" {
					sub, err := r.OpenRoot(e.Name())
					if err != nil {
						continue
					}
					err = walkUsage(sub)
					_ = sub.Close()
					if err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := walkUsage(root); err != nil {
			return Usage{}, fsError("统计", err)
		}
		return u, nil
	})
}
