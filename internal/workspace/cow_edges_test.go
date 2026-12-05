package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/rainchan/webmux/internal/pathutil"
)

func TestCowExistingBranchAndUnsupportedLayout(t *testing.T) {
	root := initRepo(t)
	s, _ := testService(t, t.TempDir(), root)
	s.UseClonePreference(func() bool { return true })
	repo := registerTest(t, s, root)
	gitTest(t, root, "branch", "existing")
	putFile(t, filepath.Join(root, ".gitmodules"), "")
	for _, mode := range []string{"existing", "new"} {
		req := CreateRequest{Mode: mode, Path: filepath.Join(t.TempDir(), "target"), Branch: mode}
		if mode == "new" {
			req.Base = "HEAD"
		}
		tree, err := s.CreateWorktree(t.Context(), repo.ID, req)
		if err != nil || tree.CopyOnWrite || !tree.Available {
			t.Fatalf("%s: %+v %v", mode, tree, err)
		}
		if mode == "new" && tree.CloneFallback != "layout" {
			t.Fatalf("layout fallback: %+v", tree)
		}
	}
}

func TestCowRecoverPublicationAndRejectReplacement(t *testing.T) {
	root := initRepo(t)
	state := t.TempDir()
	s := New(state, nil, nil, root)
	repo := registerTest(t, s, root)
	r, err := s.repository(repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	tmp, err := pathutil.MakeTemporaryDirectory(parent, ".webmux-cow-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tmp.Remove(); err != nil {
			t.Error(err)
		}
	})
	dst := filepath.Join(parent, "published")
	staged := filepath.Join(tmp.Path(), "checkout")
	gitTest(t, root, "clone", "--quiet", root, staged)
	c, err := newCowRecord(tmp, staged, dst, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.updateCowRecord(r, c, true); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = New(state, nil, nil, root)
	defer s.Close()
	r, err = s.repository(repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	copies := s.cowRecords(r)
	if len(copies) != 1 || copies[0].Staged != "" || !c.matches(dst) {
		t.Fatalf("recovered: %+v", copies)
	}
	if err = os.Rename(dst, filepath.Join(parent, "user-moved")); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dst, 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dst, "keep"), "mine")
	if err = s.removeCowDirectory(r, dst); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dst, "keep")); err != nil {
		t.Fatal(err)
	}
}

func TestCowCancellationPreservesDestination(t *testing.T) {
	root := initRepo(t)
	s, _ := testService(t, t.TempDir(), root)
	s.UseClonePreference(func() bool { return true })
	repo := registerTest(t, s, root)
	r, err := s.repository(repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dst := filepath.Join(t.TempDir(), "absent")
	if _, err = s.tryCow(ctx, r, dst, "task", gitTest(t, root, "rev-parse", "HEAD")); err == nil {
		t.Fatal("expected cancellation")
	}
	if _, err = os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestCowCloneErrors(t *testing.T) {
	for _, tc := range []struct {
		errno    syscall.Errno
		fallback string
	}{
		{syscall.EXDEV, "cross-volume"}, {syscall.EOPNOTSUPP, "unsupported"}, {syscall.EACCES, ""}, {syscall.EDQUOT, ""},
	} {
		t.Run(tc.errno.Error(), func(t *testing.T) {
			root := initRepo(t)
			s, _ := testService(t, t.TempDir(), root)
			s.UseClonePreference(func() bool { return true })
			s.cloneFile = func(string, string, os.FileMode) error { return tc.errno }
			repo := registerTest(t, s, root)
			parent := t.TempDir()
			dst := filepath.Join(parent, "target")
			tree, err := s.CreateWorktree(t.Context(), repo.ID, CreateRequest{Mode: "new", Branch: "task", Base: "HEAD", Path: dst})
			if tc.fallback != "" {
				if err != nil || tree.CloneFallback != tc.fallback || tree.CopyOnWrite {
					t.Fatalf("fallback: %+v %v", tree, err)
				}
				return
			}
			entries, readErr := os.ReadDir(parent)
			if err == nil || readErr != nil || len(entries) != 0 {
				t.Fatalf("error=%v read=%v entries=%v", err, readErr, entries)
			}
		})
	}
}
