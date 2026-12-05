package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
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

func TestCowConcurrentChangesPreserveSourceAndDestination(t *testing.T) {
	for _, scenario := range []string{"source moves", "target appears", "external symlink"} {
		t.Run(scenario, func(t *testing.T) {
			root := initRepo(t)
			if pathutil.ProbeClone(root) != "enabled" {
				t.Skip("requires a reflink volume")
			}
			s, _ := testService(t, t.TempDir(), root)
			repo := registerTest(t, s, root)
			s.UseClonePreference(func() bool { return true })
			parent := t.TempDir()
			dst := filepath.Join(parent, "target")
			outside := t.TempDir()
			link := filepath.Join(root, "build", "dependency")
			if err := os.Mkdir(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			base := gitTest(t, root, "rev-parse", "HEAD")
			var once sync.Once
			var fault error
			s.cloneFile = func(src, target string, mode os.FileMode) error {
				once.Do(func() {
					switch scenario {
					case "source moves":
						_, fault = s.git(t.Context(), root, "commit", "--allow-empty", "-m", "new tip")
					case "target appears":
						fault = os.Mkdir(dst, 0700)
						if fault == nil {
							fault = os.WriteFile(filepath.Join(dst, "keep"), []byte("owned"), 0600)
						}
					}
				})
				if fault != nil {
					return fault
				}
				return pathutil.CloneFile(src, target, mode)
			}
			tree, err := s.CreateWorktree(t.Context(), repo.ID, CreateRequest{Path: dst, Mode: "new", Branch: "task", Base: base})
			if fault != nil {
				t.Fatal(fault)
			}
			switch scenario {
			case "source moves":
				if err == nil {
					t.Fatal("expected a conflict")
				}
				if _, statErr := os.Stat(dst); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("partial checkout: %v", statErr)
				}
			case "target appears":
				data, readErr := os.ReadFile(filepath.Join(dst, "keep"))
				if err == nil || readErr != nil || string(data) != "owned" {
					t.Fatalf("target replaced: %v %q %v", err, data, readErr)
				}
			default:
				got, readErr := os.Readlink(filepath.Join(dst, "build", "dependency"))
				if err != nil || !tree.CopyOnWrite || readErr != nil || got != outside {
					t.Fatalf("link: %q %v %v", got, err, readErr)
				}
			}
		})
	}
}

func TestCowReleaseAndRebuildArchivedSession(t *testing.T) {
	h := newQuickHarness(t, "")
	if pathutil.ProbeClone(h.root) != "enabled" {
		t.Skip("requires a reflink volume")
	}
	h.s.UseClonePreference(func() bool { return true })
	tree, id := h.releasable("private-release")
	if !tree.CopyOnWrite {
		t.Fatal("expected a copy")
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitTest(t, h.root, "init", "--bare", remote)
	gitTest(t, tree.Path, "remote", "add", "origin", remote)
	gitTest(t, tree.Path, "commit", "--allow-empty", "-m", "agent work")
	gitTest(t, tree.Path, "push", "-u", "origin", "private-release")
	oid := gitTest(t, tree.Path, "rev-parse", "HEAD")
	gitTest(t, tree.Path, "switch", "-c", "extra")
	gitTest(t, tree.Path, "commit", "--allow-empty", "-m", "private")
	gitTest(t, tree.Path, "switch", "private-release")
	blocked, err := h.s.PreviewRelease(t.Context(), h.repo.ID, tree.ID)
	if err != nil || len(blocked.Blockers) == 0 {
		t.Fatalf("private branch: %+v %v", blocked, err)
	}
	gitTest(t, tree.Path, "branch", "-D", "extra")
	h.release(tree)
	preview, err := h.s.PreviewRebuild(t.Context(), id)
	if err != nil || preview.Commit != oid || len(preview.Blockers) != 0 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	restored, err := h.s.RebuildWorktree(t.Context(), id, RebuildRequest{ReleaseID: preview.ReleaseID, Mode: preview.Mode, Commit: oid})
	if err != nil || restored.Head == nil || *restored.Head != oid || restored.Path != tree.Path {
		t.Fatalf("rebuilt: %+v %v", restored, err)
	}
}

func TestCowRecoveryAfterPublishOrLostStage(t *testing.T) {
	for _, published := range []bool{false, true} {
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
		stage := filepath.Join(tmp.Path(), "checkout")
		dst := filepath.Join(parent, "final")
		gitTest(t, root, "clone", "--quiet", root, stage)
		c, err := newCowRecord(tmp, stage, dst, "main")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.updateCowRecord(r, c, true); err != nil {
			t.Fatal(err)
		}
		if published {
			if err := pathutil.PublishDirectory(stage, dst); err != nil {
				t.Fatal(err)
			}
		}
		if err := tmp.Remove(); err != nil {
			t.Fatal(err)
		}
		s.Close()
		for range 2 {
			s = New(state, nil, nil, root)
			r, err = s.repository(repo.ID)
			if err != nil {
				t.Fatal(err)
			}
			copies := s.cowRecords(r)
			if published && (len(copies) != 1 || copies[0].Staged != "" || !c.matches(dst)) {
				t.Fatalf("published: %+v", copies)
			}
			if !published && len(copies) != 0 {
				t.Fatalf("removed stage: %+v", copies)
			}
			s.Close()
		}
	}
}
