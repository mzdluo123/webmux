package codeview

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/workspace"
)

func TestVerifyChangeTargetedSemantics(t *testing.T) {
	ctx := context.Background()
	s, id, root := setup(t)
	gitTest(t, root, "init", "-q")
	gitTest(t, root, "config", "user.name", "Test")
	gitTest(t, root, "config", "user.email", "test@example.com")

	write(t, root, "staged.txt", "base\n")
	write(t, root, "unstaged.txt", "base\n")
	write(t, root, "rename-old.txt", "rename content\nline 2\n")
	gitTest(t, root, "add", ".")
	gitTest(t, root, "commit", "-qm", "initial")

	// Prepare one staged change, one unstaged change, one untracked file, and one staged rename.
	write(t, root, "staged.txt", "staged-v1\n")
	gitTest(t, root, "add", "staged.txt")
	write(t, root, "unstaged.txt", "worktree-v1\n")
	write(t, root, "untracked.txt", "new-v1\n")
	gitTest(t, root, "mv", "rename-old.txt", "rename-new.txt")

	c, err := s.Context(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := s.Changes(ctx, id, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	byPathGroup := map[string]Change{}
	for _, entry := range ch.Entries {
		byPathGroup[entry.Group+":"+entry.NewPath] = entry
	}
	b, err := s.bind(ctx, sessionScope(id, RootWorkspace))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Capture all four changes, then mutate an UNRELATED file: every verifyChange must still pass.
	stagedCh := byPathGroup["staged:staged.txt"]
	_, stagedNext, err := b.capture(ctx, stagedCh)
	if err != nil {
		t.Fatal(err)
	}
	unstagedCh := byPathGroup["unstaged:unstaged.txt"]
	_, unstagedNext, err := b.capture(ctx, unstagedCh)
	if err != nil {
		t.Fatal(err)
	}
	untrackedCh := byPathGroup["untracked:untracked.txt"]
	_, untrackedNext, err := b.capture(ctx, untrackedCh)
	if err != nil {
		t.Fatal(err)
	}
	renameCh := byPathGroup["staged:rename-new.txt"]
	_, renameNext, err := b.capture(ctx, renameCh)
	if err != nil {
		t.Fatal(err)
	}

	write(t, root, "unrelated-build-artifact.tmp", "noise\n")
	for _, tc := range []struct {
		name string
		ch   Change
		next Document
	}{
		{"staged", stagedCh, stagedNext},
		{"unstaged", unstagedCh, unstagedNext},
		{"untracked", untrackedCh, untrackedNext},
		{"rename", renameCh, renameNext},
	} {
		if err := b.verifyChange(ctx, tc.ch, tc.next); err != nil {
			t.Fatalf("%s verifyChange failed after unrelated file change: %v", tc.name, err)
		}
	}

	// 2. Mutating each target's own source must return ErrConflict.
	write(t, root, "staged.txt", "staged-v2\n")
	gitTest(t, root, "add", "staged.txt")
	if err := b.verifyChange(ctx, stagedCh, stagedNext); errorKind(err) != ErrConflict {
		t.Fatalf("staged mutation err = %v, want ErrConflict", err)
	}

	// Worktree edit after capture changes file size/identity -> ErrConflict.
	write(t, root, "unstaged.txt", "worktree-v2-longer\n")
	if err := b.verifyChange(ctx, unstagedCh, unstagedNext); errorKind(err) != ErrConflict {
		t.Fatalf("unstaged worktree edit err = %v, want ErrConflict", err)
	}

	// Staging an untracked file -> ErrConflict.
	gitTest(t, root, "add", "untracked.txt")
	if err := b.verifyChange(ctx, untrackedCh, untrackedNext); errorKind(err) != ErrConflict {
		t.Fatalf("untracked staged err = %v, want ErrConflict", err)
	}

	// Changing renamed destination -> ErrConflict.
	write(t, root, "rename-new.txt", "completely different\n")
	gitTest(t, root, "add", "rename-new.txt")
	if err := b.verifyChange(ctx, renameCh, renameNext); errorKind(err) != ErrConflict {
		t.Fatalf("rename destination mutated err = %v, want ErrConflict", err)
	}
}

func BenchmarkVerifyChangeVsFullScan(b *testing.B) {
	b.Cleanup(workspace.CloseCatFilePool)
	ctx := context.Background()
	root := b.TempDir()
	gitBench := func(args ...string) {
		b.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitBench("init", "-q")
	gitBench("config", "user.name", "Bench")
	gitBench("config", "user.email", "bench@example.com")

	for i := range 2000 {
		dir := filepath.Join(root, fmt.Sprintf("pkg-%02d", i/100))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f-%04d.txt", i)), []byte("initial\n"), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	gitBench("add", ".")
	gitBench("commit", "-qm", "initial")

	target := filepath.Join("pkg-00", "f-0000.txt")
	if err := os.WriteFile(filepath.Join(root, target), []byte("modified\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		b.Fatal(err)
	}
	bind := &binding{Root: root, Diff: true, identity: rootInfo}
	var c Change
	if _, err := bind.scanChanges(ctx, false, func(entry Change) error {
		if entry.NewPath == filepath.ToSlash(target) {
			c = entry
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	_, next, err := bind.capture(ctx, c)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("targeted_verifyChange", func(b *testing.B) {
		for range b.N {
			if err := bind.verifyChange(ctx, c, next); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("full_scanChanges", func(b *testing.B) {
		for range b.N {
			if _, err := bind.scanChanges(ctx, false, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}
