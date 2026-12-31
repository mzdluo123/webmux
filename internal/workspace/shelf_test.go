package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/statefile"
)

func TestShelfRoundTripRestoresEveryChangeExactly(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{
		"text.txt":       "one\ntwo\nthree\n",
		"no-newline.txt": "tail",
		"bin.dat":        "\x00\x01\x02base",
		"script.sh":      "#!/bin/sh\n",
		"gone.txt":       "restore me\n",
		"plain.txt":      "becomes a link\n",
		"staged.txt":     "head\n",
		"crlf.txt":       "a\r\nb\r\n",
		".gitattributes": "crlf.txt text eol=crlf\n",
	})
	if err := os.Symlink("text.txt", filepath.Join(f.dir, "link")); err != nil {
		t.Fatal(err)
	}
	f.git("add", "-A")
	f.git("commit", "-m", "link")
	f.write("staged.txt", "index\n")
	f.git("add", "staged.txt")
	base := f.tree()

	f.write("text.txt", "one\n2\nthree\nfour\n")
	f.write("no-newline.txt", "tail changed")
	f.write("bin.dat", "\x00\xff\xfe changed \x00")
	f.write("staged.txt", "worktree\n")
	f.write("crlf.txt", "a\r\nchanged\r\nb\r\n")
	f.write("nested/new dir/空 格\"quote.txt", "untracked\n")
	f.write("empty.txt", "")
	f.write("private.env", "SECRET=1\n")
	f.write("tool", "#!/bin/sh\necho\n")
	for path, mode := range map[string]os.FileMode{"private.env": 0o600, "tool": 0o755, "script.sh": 0o755} {
		if err := os.Chmod(filepath.Join(f.dir, path), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"gone.txt", "plain.txt", "link"} {
		if err := os.Remove(filepath.Join(f.dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"plain.txt": "text.txt", "link": "bin.dat"} {
		if err := os.Symlink(target, filepath.Join(f.dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	changed := f.tree()

	selection := ChangeSelection{Identities: f.identities(StageAreaUnstaged)}
	preview := f.previewShelf(selection)
	if !slices.Equal(preview.StagedPaths, []string{"staged.txt"}) {
		t.Fatalf("staged paths: %v", preview.StagedPaths)
	}
	sameTree(t, "preview", f.tree(), changed)
	result, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, "create"))
	if err != nil {
		t.Fatal(err)
	}
	sameTree(t, "shelved", f.tree(), base)
	if got := f.git("stash", "list"); got != "" {
		t.Fatalf("shelving wrote a stash: %q", got)
	}

	// The entry survives a restart and removes itself after a full restore.
	f.reopen()
	entries := f.shelves()
	if len(entries) != 1 || entries[0].ID != result.Shelf.ID || entries[0].State != ShelfComplete || entries[0].FileCount != len(selection.Identities) {
		t.Fatalf("entries after restart: %+v", entries)
	}
	back, err := f.s.PreviewShelfApply(context.Background(), f.repo.ID, f.wt, entries[0].ID)
	if err != nil || len(back.Blockers) > 0 {
		t.Fatalf("apply preview: %+v %v", back.Blockers, err)
	}
	applied, err := f.s.ExecuteShelfApply(context.Background(), f.request(back, "apply"))
	if err != nil || applied.Shelf != nil || applied.Outcome != PatchCompleted {
		t.Fatalf("apply: %+v %v", applied, err)
	}
	sameTree(t, "restored", f.tree(), changed)
	if left := f.shelves(); len(left) != 0 {
		t.Fatalf("entry left behind: %+v", left)
	}

	// Repeating either request reports the first result and changes nothing.
	again, err := f.s.ExecuteShelfApply(context.Background(), f.request(back, "apply"))
	if err != nil || again.OperationID != applied.OperationID {
		t.Fatalf("replayed apply: %+v %v", again, err)
	}
	sameTree(t, "replayed", f.tree(), changed)
}

func TestShelfTakesSelectedHunksAndLinesOnly(t *testing.T) {
	t.Parallel()
	var base []string
	for i := range 40 {
		base = append(base, strings.Repeat("x", i%7)+"line")
	}
	f := newPatchRepo(t, map[string]string{"a.txt": strings.Join(base, "\n") + "\n"})
	edited := slices.Clone(base)
	edited[2], edited[3], edited[30] = "EDIT-2", "EDIT-3", "EDIT-30"
	f.write("a.txt", strings.Join(edited, "\n")+"\n")
	want := f.tree()

	diff, err := f.s.InspectStagingFile(context.Background(), f.repo.ID, f.wt, StageAreaUnstaged, "a.txt")
	if err != nil || len(diff.Hunks) != 2 {
		t.Fatalf("hunks: %d %v", len(diff.Hunks), err)
	}
	var lines []int
	for i, line := range diff.Hunks[0].Lines {
		if line.Kind != "context" && (line.Text == "EDIT-2" || line.Text == base[2]) {
			lines = append(lines, i)
		}
	}
	for name, tc := range map[string]struct {
		selection ChangeSelection
		keeps     []string
		takes     []string
	}{
		"hunk":  {ChangeSelection{HunkIDs: []string{diff.Hunks[1].ID}}, []string{"EDIT-2", "EDIT-3"}, []string{"EDIT-30"}},
		"lines": {ChangeSelection{LineSelections: []LineSelection{{HunkID: diff.Hunks[0].ID, LineIndices: lines}}}, []string{"EDIT-3", "EDIT-30"}, []string{"EDIT-2\n"}},
	} {
		tc.selection.Identities = []StageFileIdentity{diff.Identity}
		preview := f.previewShelf(tc.selection)
		result, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, ""))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		content := f.tree()["a.txt"]
		for _, text := range tc.keeps {
			if !strings.Contains(content, text) {
				t.Fatalf("%s: %q was taken", name, text)
			}
		}
		for _, text := range tc.takes {
			if strings.Contains(content, text) {
				t.Fatalf("%s: %q was left", name, text)
			}
		}
		back, err := f.s.PreviewShelfApply(context.Background(), f.repo.ID, f.wt, result.Shelf.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.ExecuteShelfApply(context.Background(), f.request(back, "")); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sameTree(t, name, f.tree(), want)
	}
}

// Whatever instant the process dies at, each change is still in the worktree
// or in the entry on disk, and the entry can bring all of them back.
func TestShelfCrashNeverLosesChanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		stage  string
		status string
		state  string
	}{
		{"persisted", GitOpNeedsReview, ShelfPending},
		{"path:*", GitOpNeedsReview, ShelfPending},
		{"applied", GitOpSucceeded, ShelfComplete},
	} {
		t.Run(strings.Trim(tc.stage, ":*"), func(t *testing.T) {
			t.Parallel()
			f := newPatchRepo(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
			f.write("a.txt", "a changed\n")
			f.write("b.txt", "b changed\n")
			f.write("new.txt", "only copy\n")
			changed := f.tree()
			preview := f.previewShelf(ChangeSelection{Identities: f.identities(StageAreaUnstaged)})
			if _, err := f.s.ExecuteShelfCreate(crashAt(tc.stage), f.request(preview, "crash")); !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("crash: %v", err)
			}
			f.reopen()
			operations, err := f.s.ListGitOperations(f.repo.ID, f.wt, 10)
			if err != nil || len(operations) != 1 || operations[0].Status != tc.status {
				t.Fatalf("operations: %+v %v", operations, err)
			}
			entries := f.shelves()
			if len(entries) != 1 || entries[0].State != tc.state {
				t.Fatalf("entries: %+v", entries)
			}
			// A retry of the interrupted request answers from the ledger.
			replayed, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, "crash"))
			if err != nil || replayed.Shelf == nil || replayed.Shelf.ID != entries[0].ID || len(f.shelves()) != 1 {
				t.Fatalf("retry: %+v %v", replayed, err)
			}
			f.git("checkout", "--", ".")
			if err := os.RemoveAll(filepath.Join(f.dir, "new.txt")); err != nil {
				t.Fatal(err)
			}
			back, err := f.s.PreviewShelfApply(context.Background(), f.repo.ID, f.wt, entries[0].ID)
			if err != nil || len(back.Blockers) > 0 {
				t.Fatalf("recovery preview: %+v %v", back.Blockers, err)
			}
			if _, err := f.s.ExecuteShelfApply(context.Background(), f.request(back, "")); err != nil {
				t.Fatal(err)
			}
			sameTree(t, "recovered", f.tree(), changed)
		})
	}
}

// Shelf writes end with the server: an unchanged worktree proves that nothing
// happened, although no Git process was ever recorded.
func TestShelfInterruptedBeforeAnyWriteIsReportedAsFailed(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{"a.txt": "a\n"})
	f.write("a.txt", "a changed\n")
	preview := f.previewShelf(ChangeSelection{Identities: f.identities(StageAreaUnstaged)})
	stopped := context.WithValue(context.Background(), beforeOperationGitHookKey{}, func(string) bool { return false })
	if _, err := f.s.ExecuteShelfCreate(stopped, f.request(preview, "crash")); !errors.Is(err, errSimulatedCrash) {
		t.Fatalf("crash: %v", err)
	}
	kept, err := f.s.ExecuteShelfCreate(context.Background(), f.request(f.previewShelf(ChangeSelection{Identities: f.identities(StageAreaUnstaged)}), "kept"))
	if err != nil || kept.Shelf == nil {
		t.Fatalf("shelve: %+v %v", kept, err)
	}
	for _, kind := range []string{GitOpShelfApply, GitOpShelfDelete} {
		if err := f.s.recordOperationStart(GitOperation{
			ID: kind, RepositoryID: f.repo.ID, WorktreeID: f.wt, Kind: kind, Status: GitOpRunning, StartedAt: time.Now().UTC(),
			Preview: GitOperationPreview{WorktreePath: f.dir, Target: kept.Shelf.ID},
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.reopen()
	operations, err := f.s.ListGitOperations(f.repo.ID, f.wt, 10)
	if err != nil || len(operations) != 4 {
		t.Fatalf("operations: %+v %v", operations, err)
	}
	for _, op := range operations {
		want := GitOpFailed
		if op.ID == kept.OperationID {
			want = GitOpSucceeded
		}
		if op.Status != want || want == GitOpFailed && op.FailureKind != "interrupted" {
			t.Fatalf("%s: %+v, want %s", op.Kind, op, want)
		}
	}
}

func TestShelfFailureLeavesWorktreeUntouched(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*patchRepo, PatchPreview, map[string]string) {
		f := newPatchRepo(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
		f.write("a.txt", "a changed\n")
		f.write("b.txt", "b changed\n")
		f.write("new.txt", "new\n")
		return f, f.previewShelf(ChangeSelection{Identities: f.identities(StageAreaUnstaged)}), f.tree()
	}
	t.Run("write fails halfway", func(t *testing.T) {
		t.Parallel()
		f, preview, before := setup(t)
		injected := problemf(ErrUnavailable, "disk full")
		if _, err := f.s.ExecuteShelfCreate(failAt("path:b.txt", injected), f.request(preview, "x")); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("error: %v", err)
		}
		sameTree(t, "undone", f.tree(), before)
		if entries := f.shelves(); len(entries) != 0 {
			t.Fatalf("failed shelving left %+v", entries)
		}
	})
	t.Run("store unavailable", func(t *testing.T) {
		t.Parallel()
		f, preview, before := setup(t)
		f.s.shelves.handle.Close()
		if _, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, "x")); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("error: %v", err)
		}
		sameTree(t, "not persisted", f.tree(), before)
	})
	t.Run("changed after preview", func(t *testing.T) {
		t.Parallel()
		f, preview, _ := setup(t)
		f.write("b.txt", "agent wrote this\n")
		before := f.tree()
		if _, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, "x")); !errors.Is(err, ErrStale) {
			t.Fatalf("error: %v", err)
		}
		sameTree(t, "stale", f.tree(), before)
	})
	t.Run("changed while writing", func(t *testing.T) {
		t.Parallel()
		f, preview, _ := setup(t)
		ctx := context.WithValue(context.Background(), patchFaultHookKey{}, func(stage string) error {
			if stage == "path:a.txt" {
				f.write("new.txt", "agent wrote this\n")
			}
			return nil
		})
		if _, err := f.s.ExecuteShelfCreate(ctx, f.request(preview, "x")); !errors.Is(err, ErrStale) {
			t.Fatalf("error: %v", err)
		}
		tree := f.tree()
		if !strings.HasSuffix(tree["new.txt"], "agent wrote this\n") || !strings.HasSuffix(tree["a.txt"], "a changed\n") || !strings.HasSuffix(tree["b.txt"], "b changed\n") {
			t.Fatalf("tree: %v", tree)
		}
	})
	t.Run("shelf full", func(t *testing.T) {
		t.Parallel()
		f, preview, before := setup(t)
		result, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, ""))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.s.updateShelves(func(records []shelfRecord) []shelfRecord {
			for len(records) < MaxShelfEntries {
				next := records[0]
				next.ID, _ = randomID()
				records = append(records, next)
			}
			return records
		}); err != nil {
			t.Fatal(err)
		}
		f.write("a.txt", "a changed\n")
		full, err := f.s.PreviewShelfCreate(context.Background(), f.repo.ID, f.wt, ChangeSelection{Identities: f.identities(StageAreaUnstaged)})
		if err != nil || full.ConfirmationID != "" || !hasIssue(full.Blockers, "shelf_full") {
			t.Fatalf("full shelf preview: %+v %v", full, err)
		}
		if _, err := f.s.shelfRecord(f.repo.CommonDir, result.Shelf.ID); err != nil {
			t.Fatalf("an existing entry was evicted: %v", err)
		}
		if f.tree()["a.txt"] != before["a.txt"] {
			t.Fatal("refused shelving changed the worktree")
		}
	})
}

func hasIssue(issues []Issue, code string) bool {
	return slices.ContainsFunc(issues, func(issue Issue) bool { return issue.Code == code })
}

func TestShelfRefusesWhatAPatchCannotCarry(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{
		"lfs.bin":        "pointer\n",
		"mixed.txt":      "a\nb\n",
		"staged.txt":     "s\n",
		".gitattributes": "lfs.bin filter=demo\nmixed.txt text eol=lf\n",
	})
	f.write("lfs.bin", "changed\n")
	f.write("mixed.txt", "a\r\nb\n")
	f.write("staged.txt", "staged\n")
	f.git("add", "staged.txt")
	nested := filepath.Join(f.dir, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, nested, "init")
	gitTest(t, nested, "commit", "--allow-empty", "-m", "nested")
	before := f.tree()
	for path, code := range map[string]string{
		"lfs.bin": issuePatchFilter, "mixed.txt": issuePatchEOL, "nested": issuePatchSubmodule,
	} {
		preview, err := f.s.PreviewShelfCreate(context.Background(), f.repo.ID, f.wt, ChangeSelection{Identities: f.identities(StageAreaUnstaged, path)})
		if err != nil || preview.ConfirmationID != "" || !hasIssue(preview.Blockers, code) {
			t.Errorf("%s: blockers %+v, err %v", path, preview.Blockers, err)
		}
	}
	staged := ChangeSelection{Identities: f.identities(StageAreaStaged, "staged.txt")}
	if _, err := f.s.PreviewShelfCreate(context.Background(), f.repo.ID, f.wt, staged); !errors.Is(err, ErrInvalid) {
		t.Errorf("staged change: %v", err)
	}
	sameTree(t, "refused", f.tree(), before)
}

func TestShelfApplyConflictKeepsEntryAndTree(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{"a.txt": "one\ntwo\nthree\n", "b.txt": "b\n"})
	f.write("a.txt", "one\nTWO\nthree\n")
	f.write("b.txt", "bb\n")
	entry := f.shelve().Shelf
	f.write("a.txt", "one\nother\nthree\n")
	before := f.tree()
	preview, err := f.s.PreviewShelfApply(context.Background(), f.repo.ID, f.wt, entry.ID)
	if err != nil || preview.ConfirmationID != "" || !hasIssue(preview.Blockers, issuePatchConflict) {
		t.Fatalf("conflict preview: %+v %v", preview, err)
	}
	sameTree(t, "conflict", f.tree(), before)

	// Another worktree of the same repository can take it instead.
	linked := filepath.Join(t.TempDir(), "linked")
	f.git("worktree", "add", linked, "-b", "linked")
	trees, err := f.s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var linkedID string
	for _, tree := range trees[0].Worktrees {
		if tree.Kind == "linked" {
			linkedID = tree.ID
		}
	}
	preview, err = f.s.PreviewShelfApply(context.Background(), f.repo.ID, linkedID, entry.ID)
	if err != nil || len(preview.Blockers) > 0 {
		t.Fatalf("linked preview: %+v %v", preview.Blockers, err)
	}
	req := f.request(preview, "keep")
	req.KeepEntry = true
	if _, err := f.s.ExecuteShelfApply(crashAt("applied"), req); !errors.Is(err, errSimulatedCrash) {
		t.Fatal(err)
	}
	f.reopen()
	if entries := f.shelves(); len(entries) != 1 {
		t.Fatalf("entry lost after interrupted restore: %+v", entries)
	}
	operation, err := f.s.ListGitOperations(f.repo.ID, linkedID, 1)
	if err != nil || operation[0].Status != GitOpNeedsReview || !strings.Contains(operation[0].Summary, "全部取回") {
		t.Fatalf("reconciled: %+v %v", operation, err)
	}
	if got := treeOf(t, linked); !strings.HasSuffix(got["a.txt"], "one\nTWO\nthree\n") || !strings.HasSuffix(got["b.txt"], "bb\n") {
		t.Fatalf("linked worktree: %v", got)
	}
	sameTree(t, "main untouched", f.tree(), before)

	stale := ShelfDeleteRequest{RepositoryID: f.repo.ID, ShelfID: entry.ID, PatchSHA256: strings.Repeat("0", 64), ClientRequestID: "d0"}
	if _, err := f.s.DeleteShelf(context.Background(), stale); !errors.Is(err, ErrStale) {
		t.Fatalf("stale delete: %v", err)
	}
	remove := ShelfDeleteRequest{RepositoryID: f.repo.ID, ShelfID: entry.ID, PatchSHA256: entry.PatchSHA256, ClientRequestID: "d1"}
	first, err := f.s.DeleteShelf(context.Background(), remove)
	if err != nil || len(f.shelves()) != 0 {
		t.Fatalf("delete: %v", err)
	}
	if again, err := f.s.DeleteShelf(context.Background(), remove); err != nil || again != first {
		t.Fatalf("replayed delete: %+v %v", again, err)
	}
}

func TestShelfStoreIsPrivateAndLedgerHoldsNoContent(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{"a.txt": "a\n"})
	f.write("a.txt", "TOPSECRET\n")
	f.shelve()
	info, err := os.Stat(filepath.Join(f.state, "git-shelf.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("shelf file: %v %v", info, err)
	}
	ledger, err := os.ReadFile(filepath.Join(f.state, "git-operations.json"))
	if err != nil || strings.Contains(string(ledger), "TOPSECRET") {
		t.Fatalf("ledger leaks content: %v", err)
	}
	// A damaged entry makes the shelf unavailable instead of being dropped.
	f.s.Close()
	path := filepath.Join(f.state, "git-shelf.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), `"patchSha256": "`, `"patchSha256": "0`, 1)
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	f.s, _ = testService(t, f.state, f.dir)
	if _, err := f.s.ListShelves(context.Background(), f.repo.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("damaged store: %v", err)
	}
	if err := f.s.ShelvesStorageError(); err == nil || statefile.IsKind(err, statefile.Missing) {
		t.Fatalf("storage error: %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != broken {
		t.Fatal("damaged store was rewritten")
	}
}
