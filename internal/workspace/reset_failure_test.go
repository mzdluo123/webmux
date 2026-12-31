package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A commit another process adds after the last check must survive, whether it
// lands before or after the branch moved.
func TestResetKeepsConcurrentExternalCommit(t *testing.T) {
	t.Parallel()
	t.Run("before the branch moved", func(t *testing.T) {
		t.Parallel()
		f := newResetFixture(t)
		f.dirty()
		var external string
		var before map[string]string
		ctx := context.WithValue(context.Background(), beforeOperationGitHookKey{}, func(string) bool {
			f.git("commit", "--allow-empty", "--only", "-m", "external")
			external = f.head()
			before = f.content()
			return true
		})
		preview := f.previewReset(f.first, ResetHard)
		if _, err := f.reset(ctx, preview); !errors.Is(err, ErrStale) {
			t.Fatalf("err = %v, want stale", err)
		}
		f.sameContent(before, "external commit and dirty files")
		if op := f.operation(); op.Status != GitOpFailed || op.RecoveryCommand != "" || f.git("rev-parse", op.RecoveryRef) != f.second {
			t.Fatalf("operation %+v", op)
		}
		if _, err := f.reset(context.Background(), preview); !errors.Is(err, ErrStale) || f.head() != external {
			t.Fatalf("retry ran again: %v", err)
		}
	})

	t.Run("after the branch moved", func(t *testing.T) {
		t.Parallel()
		f := newResetFixture(t)
		var external string
		ctx := context.WithValue(context.Background(), afterResetMoveHookKey{}, func(string) bool {
			f.git("commit", "--allow-empty", "--only", "-m", "external")
			external = f.head()
			return true
		})
		res, err := f.reset(ctx, f.previewReset(f.first, ResetMixed))
		if err != nil || res.Outcome != ResetOutcomeNeedsReview || len(res.ReviewReasons) == 0 {
			t.Fatalf("result %+v %v", res, err)
		}
		if f.head() != external || f.operation().Status != GitOpNeedsReview {
			t.Fatalf("external commit %s is no longer HEAD", external)
		}
	})
}

// Git can refuse the index after the recovery ref exists and the branch moved.
func TestResetRollsBackWhenGitRefusesFiles(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	f.dirty()
	before := f.content()
	lock := filepath.Join(f.dir, ".git", "index.lock")
	ctx := context.WithValue(context.Background(), afterResetMoveHookKey{}, func(string) bool {
		if f.head() != f.first {
			t.Error("the branch had not moved yet")
		}
		putFile(t, lock, "")
		return true
	})
	if _, err := f.reset(ctx, f.previewReset(f.first, ResetHard)); !errors.Is(err, ErrLocked) {
		t.Fatalf("err = %v, want locked", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatalf("the foreign lock file was touched: %v", err)
	}
	f.sameContent(before, "rolled back reset")
	op := f.operation()
	if op.Status != GitOpFailed || f.git("rev-parse", op.RecoveryRef) != f.second || f.git("rev-parse", op.SnapshotRef) != op.SnapshotOID {
		t.Fatalf("operation %+v", op)
	}
}

// With only unstaged edits the index already equals the target, which must not
// pass for a finished update.
func TestResetHardInPlaceReportsRefusedFiles(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	f.write("keep.txt", "precious\n")
	before := f.content()
	ctx := context.WithValue(context.Background(), afterResetMoveHookKey{}, func(string) bool {
		putFile(t, filepath.Join(f.dir, ".git", "index.lock"), "")
		return true
	})
	if _, err := f.reset(ctx, f.previewReset(f.second, ResetHard)); !errors.Is(err, ErrLocked) {
		t.Fatalf("err = %v, want locked", err)
	}
	f.sameContent(before, "refused reset")
}

// Status hides skip-worktree edits; Git itself refuses to replace them.
func TestResetHardKeepsSkipWorktreeEdit(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	f.git("update-index", "--skip-worktree", "a.txt")
	f.write("a.txt", "precious\n")
	before := f.content()
	if _, err := f.reset(context.Background(), f.previewReset(f.first, ResetHard)); errorKind(err) != ErrConflict {
		t.Fatalf("err = %v, want conflict", err)
	}
	f.sameContent(before, "refused reset")
}

func TestResetRestartReconcilesWithoutRepeating(t *testing.T) {
	t.Parallel()
	crash := func(string) bool { return false }
	tests := []struct {
		name  string
		mode  string // "" undoes the last commit
		hook  any
		after func(f *resetFixture)
		want  string
		head  func(f *resetFixture) string
	}{
		{name: "before Git", mode: ResetHard, hook: beforeOperationGitHookKey{}, want: GitOpFailed, head: func(f *resetFixture) string { return f.second }},
		{name: "between branch and files", mode: ResetHard, hook: afterResetMoveHookKey{}, want: GitOpNeedsReview, head: func(f *resetFixture) string { return f.first }},
		{name: "after hard reset", mode: ResetHard, hook: afterOperationGitHookKey{}, want: GitOpSucceeded, head: func(f *resetFixture) string { return f.first }},
		{name: "after mixed reset", mode: ResetMixed, hook: afterOperationGitHookKey{}, want: GitOpSucceeded, head: func(f *resetFixture) string { return f.first }},
		{name: "after undo", hook: afterOperationGitHookKey{}, want: GitOpSucceeded, head: func(f *resetFixture) string { return f.first }},
		{name: "after hard reset and new edits", mode: ResetHard, hook: afterOperationGitHookKey{}, after: func(f *resetFixture) { f.write("keep.txt", "new\n") }, want: GitOpNeedsReview, head: func(f *resetFixture) string { return f.first }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			f.dirty()
			ctx := context.WithValue(context.Background(), tt.hook, crash)
			var preview ResetPreview
			run := func(ctx context.Context) (ResetResult, error) {
				if tt.mode == "" {
					return f.undo(ctx, preview, nil)
				}
				return f.reset(ctx, preview)
			}
			if tt.mode == "" {
				preview = f.previewUndo()
			} else {
				preview = f.previewReset(f.first, tt.mode)
			}
			if _, err := run(ctx); !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("err = %v", err)
			}
			if tt.after != nil {
				tt.after(f)
			}
			left := f.content()
			f.s.Close()
			f.s, _ = testService(t, f.state, f.dir)

			f.sameContent(left, "reconciliation must only read")
			op := f.operation()
			if op.Status != tt.want || f.git("rev-parse", op.RecoveryRef) != f.second || f.head() != tt.head(f) {
				t.Fatalf("operation %+v, want %s", op, tt.want)
			}
			if tt.want == GitOpNeedsReview && (op.RecoveryCommand == "" || f.git("rev-parse", op.SnapshotRef) != op.SnapshotOID) {
				t.Fatalf("operation offers no recovery: %+v", op)
			}
			if tt.mode == "" && (op.DraftOutcome != DraftOutcomeUnknown || !strings.Contains(op.Summary, shortOID(f.second))) {
				t.Fatalf("lost draft not reported: %+v", op)
			}
			res, err := run(context.Background())
			if tt.want == GitOpFailed && err == nil || tt.want != GitOpFailed && (err != nil || res.OperationID != op.ID) {
				t.Fatalf("retry: %+v %v", res, err)
			}
			f.sameContent(left, "retry must not run again")
		})
	}
}

// Whatever Git call fails, the previous commit and the uncommitted work must
// stay in place or be reachable from what the ledger reports.
func TestResetHardFaultSweep(t *testing.T) {
	t.Parallel()
	sweepGitFaults(t, "read-tree", func(t *testing.T, fault gitFault) []string {
		f := newResetFixture(t)
		f.dirty()
		before := f.content()
		preview := f.previewReset(f.first, ResetHard)
		realGit := f.s.gitPath
		calls := injectGitFault(t, f.s, fault)
		res, err := f.reset(context.Background(), preview)
		seen := calls()
		f.s.gitPath = realGit

		op, recorded := onlyOperation(t, f.s, f.repo, f.tree)
		switch {
		case err == nil:
			if res.Outcome == ResetOutcomeCompleted && (f.head() != f.first || f.git("status", "--porcelain") != "?? untracked.txt") {
				t.Fatalf("claimed success at %s: %s", f.head(), f.git("status", "--porcelain"))
			}
			if res.Outcome == ResetOutcomeCompleted {
				f.recover(res.RecoveryCommand)
				f.sameContent(before, "recovery")
			} else if f.git("rev-parse", res.SnapshotRef) != res.SnapshotOID {
				t.Fatalf("no snapshot for review: %+v", res)
			}
		case errors.Is(err, ErrUncertain):
			if !recorded || op.Status != GitOpUncertain || op.RecoveryCommand == "" || f.git("rev-parse", op.SnapshotRef) != op.SnapshotOID {
				t.Fatalf("uncertain without recovery: %+v", op)
			}
		default:
			f.sameContent(before, fmt.Sprintf("failed reset (%v)", err))
			if recorded && op.Status != GitOpFailed {
				t.Fatalf("operation %+v after %v", op, err)
			}
		}
		return seen
	})
}

func TestRecoveryRefsExpireOnlyWhenOldAndUnlisted(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	now := time.Now()
	old := fmt.Sprintf("GIT_COMMITTER_DATE=%d +0000", now.Add(-RecoveryRefTTL-time.Hour).Unix())
	create := func(ref string, env ...string) {
		t.Helper()
		gitTestEnv(t, f.dir, env, "update-ref", "--create-reflog", "-m", "webmux recovery anchor", ref, f.second)
	}
	create(recoveryRefPrefix+"expired", old)
	create(recoverySnapshotPrefix+"expired", old)
	create(recoveryRefPrefix+"listed", old)
	create(recoveryRefPrefix + "recent")
	f.git("update-ref", recoveryRefPrefix+"undated", f.second)
	if err := f.s.recordOperationStart(GitOperation{ID: "listed", RepositoryID: f.repo, WorktreeID: f.tree, Kind: GitOpReset, Status: GitOpUncertain, StartedAt: now}); err != nil {
		t.Fatal(err)
	}

	f.s.pruneRecoveryRefsBestEffort(context.Background(), f.dir, now)

	got := map[string]bool{}
	for _, ref := range strings.Fields(f.git("for-each-ref", "--format=%(refname)", "refs/webmux/")) {
		got[ref] = true
	}
	want := map[string]bool{recoveryRefPrefix + "listed": true, recoveryRefPrefix + "recent": true, recoveryRefPrefix + "undated": true}
	if !maps.Equal(got, want) {
		t.Fatalf("refs %v, want %v", got, want)
	}
}
