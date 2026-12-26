package codeview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/rainchan/webmux/internal/workspace"
)

// ErrChanged reports that a source changed after streaming started; callers
// must abort the response rather than finish it.
var ErrChanged = errors.New("内容已变化，请刷新")

// Transfer streams the exact source bytes of one snapshot side. It holds a
// transfer slot (not a service slot) until Close.
type Transfer struct {
	Name      string
	MediaType string
	Size      int64
	binding   *binding
	path      string
	file      *os.File
	identity  *identity
	oid       string
	release   func()
}

// Raw resolves a snapshot side into an opened, verified Transfer. The service
// slot is released before returning so slow clients only occupy a transfer slot.
func (s *Service) Raw(ctx context.Context, id, sid, side string) (*Transfer, error) {
	return holdTransfer(s, func() (*Transfer, error) { return s.openRaw(ctx, id, sid, side) }, func(t *Transfer, done func()) { t.release = done })
}

// NodeRaw opens the regular file nodeId of context cid for download, like
// Raw but without a snapshot: the transfer pins the file opened now.
func (s *Service) NodeRaw(ctx context.Context, id, cid, nid string) (*Transfer, error) {
	return holdTransfer(s, func() (*Transfer, error) {
		return withRoot(ctx, s, id, cid, func(b *binding) (*Transfer, error) {
			p, e := nodePath(nid)
			if e != nil {
				return nil, e
			}
			f, e := b.open(p)
			if e != nil {
				return nil, e
			}
			info, e := f.Stat()
			switch {
			case e != nil:
				_ = f.Close()
				return nil, e
			case !info.Mode().IsRegular():
				_ = f.Close()
				return nil, problemf(ErrInvalid, "目录请下载为 ZIP")
			case info.Size() > MaxDownloadBytes:
				_ = f.Close()
				return nil, problemf(ErrTooLarge, "超过 100 MiB 下载上限")
			}
			return &Transfer{Name: path.Base(p), Size: info.Size(), binding: b, path: p, file: f, identity: fileIdentity(info)}, nil
		})
	}, func(t *Transfer, done func()) { t.release = done })
}

var mediaRevision = regexp.MustCompile(`^[[:alnum:]_][[:alnum:]_./-]*([~^][0-9]*)*$`)

// RevisionRaw pins an index or commit blob in the session's Git workspace.
// Resolve the ref once so moving a branch cannot change an open transfer.
func (s *Service) RevisionRaw(ctx context.Context, id, cid, nid, rev string) (*Transfer, error) {
	return holdTransfer(s, func() (*Transfer, error) {
		return withRoot(ctx, s, id, cid, func(b *binding) (*Transfer, error) {
			if !b.Diff || b.Kind != "worktree" {
				return nil, problemf(ErrReadOnly, "Git 来源不可用")
			}
			p, err := nodePath(nid)
			if err != nil || p == "" {
				return nil, problemf(ErrInvalid, "无效文件标识")
			}
			source := "index"
			if rev != ":0" {
				if len(rev) > 256 || !mediaRevision.MatchString(rev) || strings.Contains(rev, "..") {
					return nil, problemf(ErrInvalid, "无效版本")
				}
				raw, err := git(ctx, b.Root, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
				if err != nil {
					if errorKind(err) == ErrTimeout || ctx.Err() != nil {
						return nil, err
					}
					return nil, problemf(ErrNotFound, "提交对象不存在")
				}
				source = commitSourcePrefix + strings.TrimSpace(string(raw))
				if !isCommitSource(source) {
					return nil, problemf(ErrInvalid, "无效版本")
				}
			}
			d, err := b.gitFile(ctx, p, source)
			if err != nil {
				return nil, err
			}
			if d.Size > MaxDownloadBytes {
				return nil, problemf(ErrTooLarge, "超过 100 MiB 下载上限")
			}
			if !d.Downloadable {
				return nil, problemf(ErrInvalid, "仅支持常规文件")
			}
			return &Transfer{Name: path.Base(p), Size: d.Size, MediaType: d.MediaType, binding: b, oid: d.OID}, nil
		})
	}, func(t *Transfer, done func()) { t.release = done })
}

// holdTransfer runs open while holding one of the transfer slots and hands
// the slot to the opened value through keep; a failed open frees it.
func holdTransfer[T any](s *Service, open func() (T, error), keep func(T, func())) (T, error) {
	select {
	case s.transfers <- struct{}{}:
	default:
		var zero T
		return zero, problemf(ErrBusy, "传输并发已满，请稍后重试")
	}
	done := func() { <-s.transfers }
	v, e := open()
	if e != nil {
		done()
		return v, e
	}
	keep(v, done)
	return v, nil
}
func (s *Service) openRaw(ctx context.Context, id, sid, side string) (*Transfer, error) {
	key := sessionScope(id, s.snapshotRoot(id, sid))
	return withScope(ctx, s, key, func(b *binding) (*Transfer, error) {
		return s.openRawInBinding(ctx, key, b, sid, side)
	})
}

func (s *Service) openRawInBinding(ctx context.Context, key scopeKey, b *binding, sid, side string) (*Transfer, error) {
	v, e := s.get(key, sid)
	if e != nil {
		return nil, e
	}
	var d Document
	if v.file != nil {
		d = v.file.Document
	} else if side == "old" {
		d = v.diff.Old
	} else if side == "new" {
		d = v.diff.New
	} else {
		return nil, problemf(ErrInvalid, "请选择 old/new 来源")
	}
	if d.Source == "empty" {
		return nil, problemf(ErrNotFound, "此侧内容不存在")
	}
	if d.Size > MaxDownloadBytes {
		return nil, problemf(ErrTooLarge, "超过 100 MiB 下载上限")
	}
	if !d.Downloadable {
		return nil, problemf(ErrNotFound, "此来源不是可下载的常规文件")
	}
	t := &Transfer{Name: path.Base(d.rawPath), MediaType: d.MediaType, Size: d.Size, binding: b, path: d.rawPath}
	if d.Source == "worktree" {
		if (!b.Browse && b.Kind != RootFilesystem) || d.identity == nil {
			return nil, problemf(ErrConflict, "内容已变化，请刷新")
		}
		f, e := b.open(d.rawPath)
		if e != nil {
			if errors.Is(e, os.ErrNotExist) {
				return nil, problemf(ErrConflict, "内容已变化，请刷新")
			}
			return nil, e
		}
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() || *fileIdentity(info) != *d.identity {
			_ = f.Close()
			return nil, problemf(ErrConflict, "内容已变化，请刷新")
		}
		t.file, t.identity = f, d.identity
		return t, nil
	}
	if d.Source != "index" && d.Source != "head" && !isCommitSource(d.Source) {
		return nil, problemf(ErrInvalid, "无效文件来源")
	}
	raw, e := git(ctx, b.gitCwd(), "cat-file", "-s", d.OID)
	if e != nil {
		return nil, fmt.Errorf("读取对象大小: %w", e)
	}
	size, e := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if e != nil || size != d.Size {
		return nil, problemf(ErrConflict, "内容已变化，请刷新")
	}
	t.oid = d.OID
	return t, nil
}

// Close releases the opened file and the transfer slot; safe to call twice.
func (t *Transfer) Close() {
	if t.file != nil {
		_ = t.file.Close()
		t.file = nil
	}
	if t.release != nil {
		t.release()
		t.release = nil
	}
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if e := c.ctx.Err(); e != nil {
		return 0, e
	}
	return c.r.Read(p)
}

// WriteTo copies exactly Size bytes to w. A non-nil error after any byte was
// written means the response is incomplete and must be aborted; ErrChanged
// marks a source that no longer matches the snapshot.
func (t *Transfer) WriteTo(ctx context.Context, w io.Writer) error {
	if t.file == nil {
		out := &countingWriter{w: w}
		if e := workspace.StreamGit(ctx, t.binding.gitCwd(), out, "cat-file", "blob", t.oid); e != nil {
			return e
		}
		if out.n != t.Size {
			return ErrChanged
		}
		return nil
	}
	n, e := io.CopyN(w, contextReader{ctx, t.file}, t.Size)
	if e != nil && !errors.Is(e, io.EOF) {
		return e
	}
	if e != nil || n != t.Size {
		return ErrChanged
	}
	info, e := t.file.Stat()
	if e != nil || *fileIdentity(info) != *t.identity {
		return ErrChanged
	}
	current, e := t.binding.open(t.path)
	if e != nil {
		return ErrChanged
	}
	// Read-only descriptor cleanup cannot affect the captured contents.
	defer func() { _ = current.Close() }()
	now, e := current.Stat()
	if e != nil || !os.SameFile(info, now) || *fileIdentity(now) != *t.identity {
		return ErrChanged
	}
	return nil
}
