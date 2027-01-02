package workspace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (f *patchRepo) previewPatch(patch string, updateIndex bool) PatchPreview {
	f.t.Helper()
	preview, err := f.s.PreviewPatchApply(context.Background(), f.repo.ID, f.wt, []byte(patch), updateIndex)
	if err != nil {
		f.t.Fatal(err)
	}
	return preview
}

const modifyPatch = `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
diff --git a/dir/new.txt b/dir/new.txt
new file mode 100755
--- /dev/null
+++ b/dir/new.txt
@@ -0,0 +1 @@
+created
diff --git a/old.txt b/renamed.txt
similarity index 100%
rename from old.txt
rename to renamed.txt
`

func TestPatchImportChangesWorktreeAndOnlyThenIndexIfAsked(t *testing.T) {
	t.Parallel()
	for _, updateIndex := range []bool{false, true} {
		f := newPatchRepo(t, map[string]string{"a.txt": "one\ntwo\nthree\n", "old.txt": "old\n", "other.txt": "x\n"})
		f.write("other.txt", "unrelated edit\n")
		before := f.tree()
		preview := f.previewPatch(modifyPatch, updateIndex)
		var listed []string
		for _, file := range preview.Files {
			listed = append(listed, file.Status+" "+file.Path)
		}
		if !slices.Equal(listed, []string{"M a.txt", "A dir/new.txt", "D old.txt", "A renamed.txt"}) || len(preview.Blockers) > 0 || preview.UpdateIndex != updateIndex {
			t.Fatalf("preview: %v %+v", listed, preview.Blockers)
		}
		sameTree(t, "preview", f.tree(), before)
		result, err := f.s.ExecutePatchApply(context.Background(), f.request(preview, "import"))
		if err != nil || result.Outcome != PatchCompleted || result.Shelf != nil {
			t.Fatalf("apply: %+v %v", result, err)
		}
		after := f.tree()
		if after["a.txt"] != before["a.txt"][:len("-rw-r--r-- ")]+"one\nTWO\nthree\n" || !strings.HasPrefix(after["dir/new.txt"], "-rwx") ||
			after["renamed.txt"] != before["old.txt"] || after["old.txt"] != "" || after["other.txt"] != before["other.txt"] {
			t.Fatalf("worktree: %v", after)
		}
		staged := f.git("diff", "--cached", "--name-only", "--no-renames")
		if updateIndex && staged != "a.txt\ndir/new.txt\nold.txt\nrenamed.txt" || !updateIndex && after["<index>"] != before["<index>"] {
			t.Fatalf("updateIndex=%v staged %q", updateIndex, staged)
		}
		if updateIndex {
			if status := f.git("status", "--porcelain", "a.txt", "dir/new.txt", "old.txt", "renamed.txt"); strings.Contains(status, " M") || strings.Contains(status, "??") {
				t.Fatalf("index and worktree differ: %q", status)
			}
		}
		again, err := f.s.ExecutePatchApply(context.Background(), f.request(preview, "import"))
		if err != nil || again.OperationID != result.OperationID {
			t.Fatalf("replay: %+v %v", again, err)
		}
		if fresh := f.previewPatch(modifyPatch, false); !hasIssue(fresh.Blockers, issuePatchConflict) || !strings.Contains(fresh.Blockers[0].Message, "已经包含") {
			t.Fatalf("applied twice: %+v", fresh.Blockers)
		}
	}
}

func newFilePatch(path string) string {
	return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+owned\n"
}

// Every path a patch names is checked; a plain ---/+++ patch and a git patch
// take different code paths in Git's parser.
func TestPatchImportRefusesPathsOutsideTheWorktree(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{"a.txt": "one\n"})
	outside := filepath.Join(filepath.Dir(f.dir), "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.dir, "escape")); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(f.dir, ".git", "hooks", "post-checkout")
	before := f.tree()
	for name, patch := range map[string]string{
		"parent":           newFilePatch("../outside/x"),
		"nested parent":    newFilePatch("dir/../../outside/x"),
		"absolute":         newFilePatch(outside + "/x"),
		"git dir":          newFilePatch(".git/hooks/post-checkout"),
		"git dir case":     newFilePatch(".GIT/hooks/post-checkout"),
		"nested git dir":   newFilePatch("sub/.git/config"),
		"symlink parent":   newFilePatch("escape/x"),
		"file as parent":   newFilePatch("a.txt/x"),
		"plain diff":       "--- /dev/null\n+++ b/../outside/x\n@@ -0,0 +1 @@\n+owned\n",
		"rename source":    "diff --git a/../outside/x b/x\nsimilarity index 100%\nrename from ../outside/x\nrename to x\n",
		"link then write":  "diff --git a/l b/l\nnew file mode 120000\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+" + outside + "\n\\ No newline at end of file\n" + newFilePatch("l/x"),
		"submodule":        "diff --git a/m b/m\nnew file mode 160000\n--- /dev/null\n+++ b/m\n@@ -0,0 +1 @@\n+Subproject commit " + strings.Repeat("1", 40) + "\n",
		"nothing":          "hello\n",
		"existing file":    newFilePatch("a.txt"),
		"missing preimage": "--- a/none.txt\n+++ b/none.txt\n@@ -1 +1 @@\n-x\n+y\n",
	} {
		preview, err := f.s.PreviewPatchApply(context.Background(), f.repo.ID, f.wt, []byte(patch), false)
		if err == nil && (preview.ConfirmationID != "" || len(preview.Blockers) == 0) {
			t.Errorf("%s accepted: %+v", name, preview)
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: unexpected error %v", name, err)
		}
	}
	if err := os.Remove(filepath.Join(f.dir, "escape")); err != nil {
		t.Fatal(err)
	}
	delete(before, "escape")
	sameTree(t, "refused", f.tree(), before)
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("wrote outside: %v", entries)
	}
	if _, err := os.Stat(hook); !os.IsNotExist(err) {
		t.Fatalf("hook written: %v", err)
	}
	if _, err := f.s.PreviewPatchApply(context.Background(), f.repo.ID, f.wt, bytes.Repeat([]byte("x"), MaxPatchBytes+1), false); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size limit: %v", err)
	}
}

func TestPatchImportRevalidatesPreview(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*patchRepo, PatchPreview) {
		f := newPatchRepo(t, map[string]string{"a.txt": "one\ntwo\nthree\n", "old.txt": "old\n"})
		return f, f.previewPatch(modifyPatch, true)
	}
	refused := func(t *testing.T, f *patchRepo, ctx context.Context, req PatchWriteRequest, want error) {
		t.Helper()
		before := f.tree()
		if _, err := f.s.ExecutePatchApply(ctx, req); !errors.Is(err, want) {
			t.Fatalf("error %v, want %v", err, want)
		}
		sameTree(t, "refused", f.tree(), before)
	}
	t.Run("file changed but still matches", func(t *testing.T) {
		t.Parallel()
		f, preview := setup(t)
		f.write("a.txt", "one\ntwo\nthree\nfour\n")
		refused(t, f, context.Background(), f.request(preview, "x"), ErrStale)
	})
	t.Run("other patch confirmed", func(t *testing.T) {
		t.Parallel()
		f, preview := setup(t)
		req := f.request(preview, "x")
		req.PatchSHA256 = digestHex([]byte("other"))
		refused(t, f, context.Background(), req, ErrStale)
	})
	t.Run("index lock held", func(t *testing.T) {
		t.Parallel()
		f, preview := setup(t)
		lock := filepath.Join(f.dir, ".git", "index.lock")
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.ExecutePatchApply(context.Background(), f.request(preview, "x")); !errors.Is(err, ErrBlocked) {
			t.Fatalf("locked: %v", err)
		}
		if _, err := os.Stat(lock); err != nil {
			t.Fatalf("lock file touched: %v", err)
		}
	})
	t.Run("index write fails", func(t *testing.T) {
		t.Parallel()
		f, preview := setup(t)
		lock := filepath.Join(f.dir, ".git", "index.lock")
		before := f.tree()
		ctx := context.WithValue(context.Background(), patchFaultHookKey{}, func(stage string) error {
			if stage == "applied" {
				return os.WriteFile(lock, nil, 0o600)
			}
			return nil
		})
		if _, err := f.s.ExecutePatchApply(ctx, f.request(preview, "x")); err == nil {
			t.Fatal("applied without the index")
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
		sameTree(t, "undone", f.tree(), before)
	})
	t.Run("restart during write", func(t *testing.T) {
		t.Parallel()
		f, preview := setup(t)
		if _, err := f.s.ExecutePatchApply(crashAt("path:a.txt"), f.request(preview, "x")); !errors.Is(err, errSimulatedCrash) {
			t.Fatal(err)
		}
		f.reopen()
		if _, err := f.s.ExecutePatchApply(context.Background(), f.request(preview, "x")); !errors.Is(err, ErrUncertain) {
			t.Fatalf("retry after restart: %v", err)
		}
	})
	t.Run("unstaged edits block index update", func(t *testing.T) {
		t.Parallel()
		f, _ := setup(t)
		f.write("a.txt", "one\ntwo\nthree\nfour\n")
		if preview := f.previewPatch(modifyPatch, true); !hasIssue(preview.Blockers, issuePatchIndex) {
			t.Fatalf("blockers: %+v", preview.Blockers)
		}
		if preview := f.previewPatch(modifyPatch, false); len(preview.Blockers) > 0 {
			t.Fatalf("worktree only: %+v", preview.Blockers)
		}
	})
}

func TestPatchExportAppliesElsewhere(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{
		"both.txt": "head\n", "moved.txt": "a\nb\nc\nd\ne\nf\n", "bin.dat": "\x00base", "lines.txt": "1\n2\n3\n",
	})
	for _, path := range []string{"tracked", ".gitignore"} {
		if err := os.Chmod(filepath.Join(f.dir, path), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	clean := filepath.Join(t.TempDir(), "clean")
	gitTest(t, f.dir, "worktree", "add", "--detach", clean)
	f.write("both.txt", "index\n")
	f.git("mv", "moved.txt", "renamed.txt")
	f.git("add", "both.txt")
	f.write("both.txt", "worktree\n")
	f.write("bin.dat", "\x00\xffchanged")
	f.write("new file.txt", "no newline")
	before := f.tree()

	export := func(selection ChangeSelection) PatchExport {
		t.Helper()
		patch, err := f.s.ExportPatch(context.Background(), f.repo.ID, f.wt, selection)
		if err != nil {
			t.Fatal(err)
		}
		if digestHex(patch.Patch) != patch.SHA256 || !strings.HasSuffix(patch.FileName, ".patch") || strings.ContainsAny(patch.FileName, "/\n") {
			t.Fatalf("export: %+v", patch)
		}
		return patch
	}
	applyClean := func(patch []byte) map[string]string {
		t.Helper()
		gitTest(t, clean, "checkout", "--", ".")
		gitTest(t, clean, "clean", "-fdq")
		path := filepath.Join(t.TempDir(), "x.patch")
		if err := os.WriteFile(path, patch, 0o600); err != nil {
			t.Fatal(err)
		}
		gitTest(t, clean, "apply", path)
		return treeOf(t, clean)
	}

	all := append(f.identities(StageAreaStaged), f.identities(StageAreaUnstaged)...)
	got, want := applyClean(export(ChangeSelection{Identities: all}).Patch), f.tree()
	delete(got, "<index>")
	delete(want, "<index>")
	sameTree(t, "everything", got, want)

	staged := export(ChangeSelection{Identities: f.identities(StageAreaStaged)})
	if got := applyClean(staged.Patch); !strings.HasSuffix(got["both.txt"], " index\n") || got["renamed.txt"] == "" || got["moved.txt"] != "" || got["new file.txt"] != "" {
		t.Fatalf("staged only: %v", got)
	}
	unstaged := export(ChangeSelection{Identities: f.identities(StageAreaUnstaged, "both.txt")})
	if !hasIssue(unstaged.Warnings, issuePatchIndex) || !bytes.Contains(unstaged.Patch, []byte("-index\n+worktree\n")) {
		t.Fatalf("unstaged on top of staged: %+v\n%s", unstaged.Warnings, unstaged.Patch)
	}

	f.write("lines.txt", "one\n2\nthree\n")
	diff, err := f.s.InspectStagingFile(context.Background(), f.repo.ID, f.wt, StageAreaUnstaged, "lines.txt")
	if err != nil {
		t.Fatal(err)
	}
	var first []int
	for i, line := range diff.Hunks[0].Lines {
		if line.Text == "1" || line.Text == "one" {
			first = append(first, i)
		}
	}
	partial := export(ChangeSelection{Identities: []StageFileIdentity{diff.Identity}, LineSelections: []LineSelection{{HunkID: diff.Hunks[0].ID, LineIndices: first}}})
	if got := applyClean(partial.Patch); !strings.HasSuffix(got["lines.txt"], " one\n2\n3\n") {
		t.Fatalf("selected lines: %q", got["lines.txt"])
	}
	stale := diff.Identity
	stale.TargetSHA256 = digestHex([]byte("old"))
	if _, err := f.s.ExportPatch(context.Background(), f.repo.ID, f.wt, ChangeSelection{Identities: []StageFileIdentity{stale}}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale export: %v", err)
	}
	if f.tree()["<index>"] != before["<index>"] {
		t.Fatal("export changed the index")
	}
}
