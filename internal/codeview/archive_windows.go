//go:build windows

package codeview

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Archive streams one directory as a ZIP file. It holds the opened directory
// root and a transfer slot until Close.
type Archive struct {
	Name    string
	root    *os.Root
	rel     string
	prefix  string
	kind    string
	ignored ignoredPaths
	release func()
}

func (s *Service) Archive(ctx context.Context, id, cid, nid string, include bool) (*Archive, error) {
	return holdTransfer(s, func() (*Archive, error) {
		return withRoot(ctx, s, id, cid, func(b *binding) (*Archive, error) {
			if !b.Browse {
				return nil, problemf(ErrReadOnly, "当前上下文没有可用工作树文件目录")
			}
			p, e := nodePath(nid)
			if e != nil {
				return nil, e
			}
			a := &Archive{rel: p, kind: b.Kind, ignored: ignoredPaths{}}
			if b.Ignore && !include {
				ignored, limited, e := b.searchIgnored(ctx)
				if e != nil {
					return nil, e
				}
				if limited {
					return nil, problemf(ErrTooLarge, "忽略项过多，无法打包")
				}
				a.ignored = ignored
			}
			if a.root, e = b.openRootDir(p); e != nil {
				return nil, fsError("打包", e)
			}
			a.prefix = path.Base(p)
			if p == "" {
				a.prefix = filepath.Base(b.Root)
			}
			a.Name = a.prefix + ".zip"
			if e := a.budget(ctx); e != nil {
				_ = a.root.Close()
				return nil, e
			}
			return a, nil
		})
	}, func(a *Archive, done func()) { a.release = done })
}

func (a *Archive) walk(ctx context.Context, r *os.Root, rel string, fn func(parent *os.Root, name, rel, kind string, info os.FileInfo) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := r.Open(".")
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.EqualFold(name, ".git") {
			continue
		}
		childRel := joinRel(rel, name)
		fullRel := joinRel(a.rel, childRel)
		if a.ignored != nil && a.ignored.contains(fullRel) {
			continue
		}
		kind, info, err := statKind(r, name, a.kind)
		if err != nil {
			return err
		}
		if kind == "boundary" || kind == "symlink" || kind == "special" {
			continue
		}
		if err := fn(r, name, childRel, kind, info); err != nil {
			return err
		}
		if kind == "directory" {
			sub, err := r.OpenRoot(name)
			if err != nil {
				return err
			}
			subStat, stErr := sub.Stat(".")
			if stErr != nil || !os.SameFile(info, subStat) {
				_ = sub.Close()
				return problemf(ErrConflict, "路径已改变，请刷新")
			}
			err = a.walk(ctx, sub, childRel, fn)
			_ = sub.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Archive) budget(ctx context.Context) error {
	var total int64
	entries := 0
	return a.walk(ctx, a.root, "", func(_ *os.Root, _, _, kind string, info os.FileInfo) error {
		entries++
		if entries > MaxTransferEntries {
			return problemf(ErrTooLarge, "文件数量超过打包上限")
		}
		if kind == "file" {
			total += info.Size()
			if total > MaxDownloadBytes {
				return problemf(ErrTooLarge, "打包体积超过上限")
			}
		}
		return nil
	})
}

func (a *Archive) WriteTo(ctx context.Context, w io.Writer) error {
	zw := zip.NewWriter(w)
	var remaining int64 = MaxDownloadBytes
	entries := 0
	err := a.walk(ctx, a.root, "", func(parent *os.Root, name, childRel, kind string, info os.FileInfo) error {
		entries++
		if entries > MaxTransferEntries {
			return problemf(ErrTooLarge, "文件数量超过打包上限")
		}
		zipName := path.Join(a.prefix, childRel)
		if kind == "directory" {
			_, err := zw.CreateHeader(&zip.FileHeader{Name: zipName + "/", Method: zip.Store, Modified: info.ModTime()})
			return err
		}
		f, err := parent.Open(name)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || !os.SameFile(info, st) {
			return problemf(ErrConflict, "路径已改变，请刷新")
		}
		hdr := &zip.FileHeader{Name: zipName, Method: zip.Deflate, Modified: st.ModTime()}
		dst, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		n, err := io.Copy(dst, contextReader{ctx, io.LimitReader(f, remaining+1)})
		if err != nil {
			return err
		}
		if n > remaining {
			return problemf(ErrTooLarge, "打包体积超过上限")
		}
		remaining -= n
		return nil
	})
	closeErr := zw.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (a *Archive) Close() {
	if a.root != nil {
		_ = a.root.Close()
		a.root = nil
	}
	if a.release != nil {
		a.release()
		a.release = nil
	}
}

// Upload streams one uploaded file into a target directory.
type Upload struct {
	binding   *binding
	root      *os.Root
	parent    string
	name      string
	temp      string
	file      *os.File
	committed bool
	release   func()
}

func (s *Service) Upload(ctx context.Context, id, cid, nid, filename string) (*Upload, error) {
	name, err := cleanName(path.Base(strings.ReplaceAll(filename, `\`, "/")))
	if err != nil {
		return nil, err
	}
	return holdTransfer(s, func() (*Upload, error) {
		return withRoot(ctx, s, id, cid, func(b *binding) (*Upload, error) {
			if err := b.requireWrite(); err != nil {
				return nil, err
			}
			p, err := nodePath(nid)
			if err != nil {
				return nil, err
			}
			dir, err := b.openRootDir(p)
			if err != nil {
				return nil, fsError("上传", err)
			}
			u := &Upload{binding: b, root: dir, parent: p, name: name}
			u.temp, err = reserve(".webmux-upload-"+random(), func(c string) error {
				file, e := dir.OpenFile(c, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
				if e == nil {
					u.file = file
				}
				return e
			})
			if err != nil {
				_ = dir.Close()
				return nil, fsError("上传", err)
			}
			return u, nil
		})
	}, func(u *Upload, done func()) { u.release = done })
}

func (u *Upload) Write(src io.Reader, limit int64) error {
	n, err := io.Copy(u.file, io.LimitReader(src, limit+1))
	if err != nil {
		return fsError("上传", err)
	}
	if n > limit {
		return problemf(ErrTooLarge, "上传文件超过大小限制")
	}
	return nil
}

func (u *Upload) Commit() (Mutation, error) {
	if err := u.file.Close(); err != nil {
		return Mutation{}, fsError("上传", err)
	}
	u.file = nil
	placed, err := reserve(u.name, func(c string) error {
		return placeNoOverwrite(u.root, u.temp, c, false)
	})
	if err != nil {
		return Mutation{}, fsError("上传", err)
	}
	u.committed = true
	return Mutation{Nodes: []Node{u.binding.node(joinRel(u.parent, placed), "file")}}, nil
}

func (u *Upload) Close() {
	if u.file != nil {
		_ = u.file.Close()
		u.file = nil
	}
	if !u.committed && u.root != nil {
		_ = u.root.Remove(u.temp)
	}
	if u.root != nil {
		_ = u.root.Close()
		u.root = nil
	}
	if u.release != nil {
		u.release()
		u.release = nil
	}
}
