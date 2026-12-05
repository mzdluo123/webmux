package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/pathutil"
)

func TestCowWorktreeSelectedCommitAndPush(t *testing.T) {
	isolateGit(t)
	root := initRepo(t)
	if pathutil.ProbeClone(root) != "enabled" {
		t.Skip("requires a reflink volume")
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitTest(t, root, "init", "--bare", remote)
	gitTest(t, root, "remote", "add", "origin", remote)
	gitTest(t, root, "config", "remote.origin.pushurl", remote)
	base := gitTest(t, root, "rev-parse", "HEAD")
	putFile(t, filepath.Join(root, "tracked"), "later")
	gitTest(t, root, "commit", "-am", "later")
	putFile(t, filepath.Join(root, "tracked"), "dirty")
	putFile(t, filepath.Join(root, ".env"), "local")
	putFile(t, filepath.Join(root, "untracked"), "private")
	s, _ := testService(t, t.TempDir(), root)
	s.UseClonePreference(func() bool { return true })
	r := registerTest(t, s, root)
	path := filepath.Join(t.TempDir(), "copy")
	ctx := context.Background()
	tree, err := s.CreateWorktree(ctx, r.ID, CreateRequest{Path: path, Branch: "task", Base: base, Mode: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if !tree.CopyOnWrite || !tree.Available || tree.Head == nil || *tree.Head != base {
		t.Fatalf("copy: %+v", tree)
	}
	if a := s.association(ctx, path); a == nil || a.RepositoryID != r.ID || a.WorktreeID != tree.ID {
		t.Fatalf("association: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(path, "untracked")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("untracked: %v", err)
	}
	for name, want := range map[string]string{"tracked": "original\n", ".env": "local"} {
		data, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q, %v", name, data, err)
		}
	}
	if gitTest(t, path, "remote", "get-url", "--push", "origin") != remote {
		t.Fatal("push target changed")
	}
	putFile(t, filepath.Join(path, ".env"), "changed in copy")
	if data, err := os.ReadFile(filepath.Join(root, ".env")); err != nil || string(data) != "local" {
		t.Fatalf("ignored source file: %q %v", data, err)
	}
	sourceHead := gitTest(t, root, "rev-parse", "HEAD")
	putFile(t, filepath.Join(path, "tracked"), "agent")
	gitTest(t, path, "commit", "-am", "agent")
	gitTest(t, path, "commit", "--amend", "-m", "amended task")
	gitTest(t, path, "rebase", "--force-rebase", base)
	if gitTest(t, root, "rev-parse", "HEAD") != sourceHead || gitTest(t, root, "branch", "--list", "task") != "" {
		t.Fatal("task ref changed in source")
	}
	preview, err := s.PreviewRemoval(ctx, r.ID, tree.ID)
	if err != nil || len(preview.Blockers) == 0 {
		t.Fatalf("unpushed preview: %+v %v", preview, err)
	}
	gitTest(t, path, "push", "-u", "origin", "task")
	preview, err = s.PreviewRemoval(ctx, r.ID, tree.ID)
	if err != nil || len(preview.Blockers) != 0 {
		t.Fatalf("pushed preview: %+v %v", preview, err)
	}
	putFile(t, filepath.Join(path, "tracked"), "stash-only")
	gitTest(t, path, "stash", "push", "-m", "task stash")
	blocked, err := s.PreviewRemoval(ctx, r.ID, tree.ID)
	if err != nil || len(blocked.Blockers) == 0 {
		t.Fatalf("private stash: %+v %v", blocked, err)
	}
	gitTest(t, path, "stash", "drop")
	preview, err = s.PreviewRemoval(ctx, r.ID, tree.ID)
	if err != nil || len(preview.Blockers) != 0 {
		t.Fatalf("clean preview: %+v %v", preview, err)
	}
	if err = s.RemoveWorktree(ctx, r.ID, tree.ID, RemoveRequest{ConfirmationID: preview.ConfirmationID, Mode: "safe"}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("copy still present", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "tracked"))
	if err != nil || string(data) != "dirty" {
		t.Fatalf("source changed: %q %v", data, err)
	}
}
