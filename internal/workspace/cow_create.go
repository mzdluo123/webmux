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

	"github.com/rainchan/webmux/internal/pathutil"
	"golang.org/x/sync/errgroup"
)

var errCloneLayout = errors.New("repository layout requires native worktree")

func (s *Service) UseClonePreference(enabled func() bool) { s.cloneEnabled = enabled }

// Copy the working directory independently of Git metadata. A linked checkout's
// .git file, or a copied worktrees/ entry, points back to the source repository.
func cloneWorkingDirectory(ctx context.Context, src, dst string, cloneFile func(string, string, os.FileMode) error) error {
	group, workerCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	walkErr := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = workerCtx.Err(); err != nil {
			return err
		}
		if path == src {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == ".git" && d.IsDir() {
			return filepath.SkipDir
		}
		if d.Name() == ".git" {
			return errCloneLayout
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.Mkdir(target, info.Mode().Perm()|0700)
		case d.Type()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			group.Go(func() error { return cloneFile(path, target, info.Mode()) })
			return nil
		default:
			return errCloneLayout
		}
	})
	if err := group.Wait(); err != nil {
		return err
	}
	return walkErr
}

func (s *Service) tryCow(ctx context.Context, r *repositoryState, path, branch, oid string) (created bool, err error) {
	src := r.entry.AnchorPath
	if r.entry.CommonDir != filepath.Join(src, ".git") {
		return false, errCloneLayout
	}
	if _, err = os.Stat(filepath.Join(src, ".gitmodules")); err == nil {
		return false, errCloneLayout
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	files, err := s.git(ctx, src, "ls-tree", "-r", oid)
	if err != nil {
		return false, err
	}
	if bytes.HasPrefix(files, []byte("160000 ")) || bytes.Contains(files, []byte("\n160000 ")) {
		return false, errCloneLayout
	}
	sourceHead, err := s.git(ctx, src, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return false, err
	}
	parent := filepath.Dir(path)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return false, err
	}
	tmp, err := pathutil.MakeTemporaryDirectory(parent, ".webmux-cow-")
	if err != nil {
		return false, err
	}
	defer func() {
		if cleanupErr := tmp.Remove(); cleanupErr != nil {
			err = fmt.Errorf("清理副本临时目录: %w", cleanupErr)
		}
	}()
	dst := filepath.Join(tmp.Path(), "checkout")
	if err = os.Mkdir(dst, 0700); err != nil {
		return false, err
	}
	cloneFile := s.cloneFile
	if cloneFile == nil {
		cloneFile = pathutil.CloneFile
	}
	if err = cloneWorkingDirectory(ctx, src, dst, cloneFile); err != nil {
		return false, err
	}
	// Build the administrative directory in an empty sibling. No source hooks,
	// gitdir links, alternates or working-tree configuration may operate on src.
	meta := filepath.Join(tmp.Path(), "metadata")
	if _, err = s.git(ctx, src, "clone", "--template=", "--no-tags", "--local", "--no-checkout", "--", src, meta); err != nil {
		return false, err
	}
	if _, err = os.Lstat(filepath.Join(meta, ".git", "objects", "info", "alternates")); err == nil {
		return false, errCloneLayout
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err = pathutil.PublishDirectory(filepath.Join(meta, ".git"), filepath.Join(dst, ".git")); err != nil {
		return false, err
	}
	if _, err = s.git(ctx, dst, "remote", "remove", "origin"); err != nil {
		return false, err
	}
	exclude := filepath.Join(r.entry.CommonDir, "info", "exclude")
	if info, statErr := os.Lstat(exclude); statErr == nil {
		if !info.Mode().IsRegular() {
			return false, errCloneLayout
		}
		dir := filepath.Join(dst, ".git", "info")
		if err = os.MkdirAll(dir, 0700); err != nil {
			return false, err
		}
		if err = pathutil.CloneFile(exclude, filepath.Join(dir, "exclude"), info.Mode()); err != nil {
			return false, err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return false, statErr
	}
	if err = s.copyCloneOrigin(ctx, src, dst); err != nil {
		return false, err
	}
	// Seed the index with the source tree so tracked paths deleted by the target
	// are removed even if the target now ignores them.
	for _, args := range [][]string{{"reset", "--mixed", "--quiet", outputLine(sourceHead)}, {"reset", "--hard", outputLine(sourceHead)}, {"clean", "-fd", "--"}, {"-c", "core.hooksPath=/dev/null", "checkout", "-f", "-b", branch, oid}, {"clean", "-fd", "--"}} {
		if _, err = s.git(ctx, dst, args...); err != nil {
			return false, err
		}
	}
	if head, err := s.git(ctx, dst, "rev-parse", "HEAD"); err != nil || outputLine(head) != oid {
		return false, problemf(ErrConflict, "副本基线已变化")
	}
	if observed, e := s.git(ctx, src, "rev-parse", "HEAD"); e != nil || outputLine(observed) != outputLine(sourceHead) {
		return false, problemf(ErrConflict, "复制期间源分支已变化，请重试")
	}
	record, err := newCowRecord(tmp, dst, path, branch)
	if err != nil {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, err
	}
	if err = s.updateCowRecord(r, record, true); err != nil {
		return false, err
	}
	if err = pathutil.PublishDirectory(dst, path); err != nil {
		return false, errors.Join(err, s.updateCowRecord(r, record, false))
	}
	record.Staged = ""
	return true, s.updateCowRecord(r, record, true)
}

func (s *Service) copyCloneOrigin(ctx context.Context, src, dst string) error {
	remotes, err := s.git(ctx, src, "remote")
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(string(remotes)), "origin") {
		return nil
	}
	for _, key := range []string{"url", "pushurl", "fetch"} {
		data, run := s.runGit(ctx, src, nil, "config", "--null", "--get-all", "remote.origin."+key)
		if run.err != nil {
			if run.ctxErr != nil {
				return run.ctxErr
			}
			if data.Len() == 0 && run.stderr == "" {
				continue
			}
			return run.err
		}
		for _, v := range bytes.Split(bytes.TrimSuffix(data.Bytes(), []byte{0}), []byte{0}) {
			value := string(v)
			if key != "fetch" && !filepath.IsAbs(value) && !strings.Contains(value, ":") {
				value = filepath.Join(src, value)
			}
			if _, err = s.git(ctx, dst, "config", "--add", "remote.origin."+key, value); err != nil {
				return err
			}
		}
	}
	return nil
}
