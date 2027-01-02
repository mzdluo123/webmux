package workspace

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Status and stash never show an edit behind skip-worktree. Git refuses to
// replace the file when the target changes it, and overwrites it when sparse
// checkout is on and its patterns include the file.
func TestResetNeverLosesSkipWorktreeEdits(t *testing.T) {
	t.Parallel()
	const changed, same = "a.txt", "keep.txt" // by the target commit
	skip := []string{"--skip-worktree"}
	both := []string{"--skip-worktree", "--assume-unchanged"}
	sparse := map[string]string{"core.sparseCheckout": "true"}
	expectFiles := map[string]string{"core.sparseCheckout": "true", "sparse.expectFilesOutsideOfPatterns": "true"}
	tests := []struct {
		name   string
		config map[string]string
		flags  []string
		path   string
		mode   string
		want   string // flag named by the blocker, "" when the reset runs
	}{
		{"hard, target changes it", nil, skip, changed, ResetHard, "skip-worktree"},
		{"hard, target keeps it", nil, skip, same, ResetHard, ""},
		{"hard, both flags, target changes it", nil, both, changed, ResetHard, "skip-worktree"},
		{"hard, both flags, target keeps it", nil, both, same, ResetHard, ""},
		{"mixed, target changes it", nil, skip, changed, ResetMixed, "skip-worktree"},
		{"mixed, target keeps it", nil, skip, same, ResetMixed, ""},
		{"mixed, both flags, target changes it", nil, both, changed, ResetMixed, "skip-worktree"},
		// Git drops the flag of files a sparse checkout finds on disk.
		{"sparse hard, target changes it", sparse, skip, changed, ResetHard, ""},
		{"sparse hard, target keeps it", sparse, skip, same, ResetHard, ""},
		{"sparse hard, both flags, target keeps it", sparse, both, same, ResetHard, "assume-unchanged"},
		{"sparse mixed, target changes it", sparse, skip, changed, ResetMixed, ""},
		{"sparse keeping the flag, hard, target changes it", expectFiles, skip, changed, ResetHard, "skip-worktree"},
		{"sparse keeping the flag, hard, target keeps it", expectFiles, skip, same, ResetHard, "skip-worktree"},
		{"sparse keeping the flag, hard, both flags, target keeps it", expectFiles, both, same, ResetHard, "skip-worktree"},
		{"sparse keeping the flag, mixed, target keeps it", expectFiles, skip, same, ResetMixed, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			for _, flag := range tt.flags {
				f.git("update-index", flag, tt.path)
			}
			f.write(tt.path, "precious\n")
			for key, value := range tt.config {
				f.git("config", key, value)
			}
			f.write(".git/info/sparse-checkout", "/*\n")
			before := f.content()

			preview := f.previewReset(f.first, tt.mode)
			if tt.want != "" {
				if codes := issueCodes(preview.Blockers); !slices.Equal(codes, []string{"hidden_changes"}) ||
					!strings.Contains(preview.Blockers[0].Message, tt.path) || !strings.Contains(preview.Blockers[0].Message, "--no-"+tt.want) {
					t.Fatalf("blockers %+v, want %s for %s", preview.Blockers, tt.want, tt.path)
				}
				f.sameContent(before, "preview")
				return
			}
			res, err := f.reset(context.Background(), preview)
			if err != nil || res.Outcome != ResetOutcomeCompleted || f.head() != f.first {
				t.Fatalf("result %+v err %v", res, err)
			}
			if f.content()["file "+tt.path] == "precious\n" {
				return
			}
			f.recover(res.RecoveryCommand)
			if got := f.content()["file "+tt.path]; got != "precious\n" {
				t.Fatalf("%s holds %q after recovery", tt.path, got)
			}
		})
	}
}

// Files a sparse checkout leaves out are skip-worktree entries too; they are
// not on disk and must neither block a reset nor appear after it.
func TestResetWorksInSparseCheckout(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{ResetHard, ResetMixed} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			f.write("out/deep/o.txt", "1\n")
			f.write("out/same.txt", "same\n")
			f.git("add", ".")
			f.git("commit", "-m", "outside")
			f.first = f.head()
			f.write("out/deep/o.txt", "2\n")
			f.write("a.txt", "3\n")
			f.git("commit", "-a", "-m", "change both")
			f.git("sparse-checkout", "set", "--no-cone", "/*", "!/out/")
			f.write("keep.txt", "edited\n")
			before := f.content()

			preview := f.previewReset(f.first, mode)
			res, err := f.reset(context.Background(), preview)
			if err != nil || res.Outcome != ResetOutcomeCompleted {
				t.Fatalf("result %+v err %v", res, err)
			}
			if _, err := os.Lstat(filepath.Join(f.dir, "out")); !os.IsNotExist(err) {
				t.Fatalf("reset wrote files outside the sparse checkout: %v", err)
			}
			f.recover(res.RecoveryCommand)
			f.sameContent(before, "recovery command")
		})
	}
}

// Re-applying sparse patterns writes a skipped entry back and would replace an
// untracked file that took the place of its directory.
func TestResetHardKeepsFileReplacingSkippedDirectory(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	f.write("out/o.txt", "1\n")
	f.git("add", ".")
	f.git("commit", "-m", "outside")
	f.first = f.head()
	f.write("a.txt", "3\n")
	f.git("commit", "-a", "-m", "change another file")
	f.git("update-index", "--skip-worktree", "out/o.txt")
	f.git("config", "core.sparseCheckout", "true")
	f.write(".git/info/sparse-checkout", "/*\n")
	if err := os.RemoveAll(filepath.Join(f.dir, "out")); err != nil {
		t.Fatal(err)
	}
	f.write("out", "precious\n")

	preview := f.previewReset(f.first, ResetHard)
	if codes := issueCodes(preview.Blockers); !slices.Equal(codes, []string{"untracked_overwrite"}) || !strings.Contains(preview.Blockers[0].Message, "：out；") {
		t.Fatalf("blockers %+v", preview.Blockers)
	}
}
