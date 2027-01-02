package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// conflictFirst applies the change of b.txt before the commit that adds it.
func (f *planFixture) conflictFirst(rest ...RebasePlanStep) []RebasePlanStep {
	return append([]RebasePlanStep{f.step(3, RebasePick)}, rest...)
}

func (f *planFixture) resolve(content string) {
	f.t.Helper()
	f.write("b.txt", content)
	f.git("add", "b.txt")
}

// The plan and the messages have to survive a restart between any two stops.
func TestRebasePlanConflictsAndRestart(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	old := f.head()
	res := f.mustExecute(DivergenceOutcomeConflicted, f.conflictFirst(
		f.step(1, RebasePick, "b in one step\n\n# kept"), f.step(4, RebaseSquash), f.step(0, RebaseReword, "a, reworded"), f.step(2, RebaseDrop),
	)...)
	if !res.InProgress.Interactive || res.InProgress.StepCurrent != 1 || res.InProgress.StepTotal != 5 || res.InProgress.StoppedCommitOID != f.commits[3] ||
		res.InProgress.OrigHeadOID != old || f.git("rev-parse", res.RecoveryRef) != old {
		t.Fatalf("stop: %+v", res)
	}
	if _, err := f.resume(); !isSubkind(err, ErrConflicted) {
		t.Fatalf("continued with conflicts: %v", err)
	}
	f.restart()
	f.resolve("two\n")
	res = f.mustResume(DivergenceOutcomeConflicted) // now adding b.txt conflicts
	if res.InProgress.StepCurrent != 2 {
		t.Fatalf("second stop: %+v", res.InProgress)
	}
	f.restart()
	f.resolve("both\n")
	res = f.mustResume(DivergenceOutcomeCompleted)
	if len(res.ReviewReasons) > 0 || res.PreviousHeadOID != old || res.RecoveryCommand == "" {
		t.Fatalf("finished: %+v", res)
	}
	f.wantHistory(byAuthor("change b", 3), byAuthor("b in one step\n\n# kept", 1), byAuthor("a, reworded", 0))
	if op := f.planOperation(); op.Status != GitOpSucceeded || op.RecoveryCommand != res.RecoveryCommand || op.ActualOID != f.head() {
		t.Fatalf("plan entry: %+v", op)
	}
	f.recover(res.RecoveryCommand)
	if f.head() != old {
		t.Fatal("recovery command did not restore HEAD")
	}
}

// Git drops a pick whose resolution is empty, and would then melt the fixups
// planned into it into the commit before.
func TestRebasePlanConflictResolvedToNothing(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.mustExecute(DivergenceOutcomeConflicted,
		f.step(0, RebasePick), f.step(3, RebasePick), f.step(4, RebaseFixup), f.step(1, RebaseDrop), f.step(2, RebaseReword, "empty"))
	f.git("rm", "-q", "--cached", "b.txt")
	if err := os.Remove(filepath.Join(f.dir, "b.txt")); err != nil {
		t.Fatal(err)
	}
	f.mustResume(DivergenceOutcomeCompleted)
	f.wantHistory(byAuthor("add a", 0), byAuthor("change b", 3), byAuthor("empty", 2))
	if files := f.git("show", "--format=", "--name-only", "HEAD~1"); files != "e.txt" {
		t.Fatalf("melted into the wrong commit: %q", files)
	}
}

func TestRebasePlanConflictInsideGroup(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.mustExecute(DivergenceOutcomeConflicted,
		f.step(0, RebasePick, "all"), f.step(3, RebaseSquash), f.step(1, RebaseSquash), f.step(2, RebasePick), f.step(4, RebasePick))
	f.resolve("two\n")
	f.mustResume(DivergenceOutcomeConflicted)
	f.resolve("two\n")
	res := f.mustResume(DivergenceOutcomeCompleted)
	f.wantHistory(byAuthor("all", 0), byAuthor("nothing yet", 2), byAuthor("add e", 4))
	if !strings.Contains(res.Summary, "一致") {
		t.Fatalf("summary %q", res.Summary)
	}
}

func TestRebasePlanAbortRestoresHead(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.write("untracked.txt", "mine\n")
	before := f.content()
	preview := f.preview()
	steps := f.conflictFirst(f.step(1, RebasePick), f.step(2, RebaseDrop), f.step(4, RebaseDrop), f.step(0, RebaseDrop))
	if res, err := f.execute(context.Background(), preview, steps...); err != nil || res.Outcome != DivergenceOutcomeConflicted {
		t.Fatalf("%+v %v", res, err)
	}
	f.restart()
	if res, err := f.abort(); err != nil || res.Outcome != DivergenceOutcomeAborted {
		t.Fatalf("abort: %+v %v", res, err)
	}
	f.sameContent(before, "abort must restore everything")
	if op := f.planOperation(); op.Status != GitOpFailed || op.FailureKind != "aborted" || op.RecoveryCommand != "" {
		t.Fatalf("plan entry: %+v", op)
	}
	if _, err := f.execute(context.Background(), preview, steps...); err == nil || f.inProgress().Active {
		t.Fatalf("repeated request ran the plan again: %v", err)
	}
	f.sameContent(before, "repeated request must change nothing")
}

// git rebase --abort would take a branch back that something else advanced.
func TestRebasePlanAbortKeepsForeignBranchMove(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.mustExecute(DivergenceOutcomeConflicted, f.conflictFirst(f.step(1, RebaseDrop), f.step(2, RebaseDrop), f.step(4, RebaseDrop), f.step(0, RebaseDrop))...)
	foreign := f.git("commit-tree", "-p", f.commits[4], "-m", "foreign", f.commits[4]+"^{tree}")
	f.git("update-ref", "refs/heads/main", foreign)
	preview, err := f.s.PreviewAbortOperation(context.Background(), f.repo, f.tree)
	if err != nil || !hasBlocker(preview.Blockers, "branch_moved") {
		t.Fatalf("%+v %v", preview.Blockers, err)
	}
	f.resolve("two\n")
	res := f.mustResume(DivergenceOutcomeNeedsReview)
	if !res.InProgress.Active || f.git("rev-parse", "main") != foreign {
		t.Fatalf("foreign commit left the branch: %+v", res)
	}
}

func TestRebasePlanMessageHooks(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	before := f.content()
	f.hook("commit-msg", `grep -q forbidden "$1" && { echo "no such word" >&2; exit 1; }; echo >>"$1"; echo "Change-Id: I1" >>"$1"`)
	_, err := f.execute(context.Background(), f.preview(), append(f.picks(0)[:4], f.step(4, RebaseReword, "forbidden"))...)
	if !isSubkind(err, ErrHookFailed) || !strings.Contains(err.Error(), "no such word") {
		t.Fatalf("err = %v", err)
	}
	f.sameContent(before, "a rejected message must change nothing")
	f.mustExecute(DivergenceOutcomeCompleted, append(f.picks(0)[:4], f.step(4, RebaseReword, "allowed"))...)
	if got := strings.TrimSpace(f.git("log", "-1", "--format=%B")); got != "allowed\n\nChange-Id: I1" {
		t.Fatalf("message %q", got)
	}
}

func TestRebasePlanReportsHookThatRewritesMessages(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.hook("prepare-commit-msg", `echo "added by hook" >>"$1"`)
	res := f.mustExecute(DivergenceOutcomeNeedsReview, append([]RebasePlanStep{f.step(1, RebasePick), f.step(0, RebasePick)}, f.picks(2)...)...)
	if res.InProgress.Active || res.RecoveryCommand == "" || len(res.ReviewReasons) == 0 || f.planOperation().Status != GitOpNeedsReview {
		t.Fatalf("%+v", res)
	}
}

func TestRebasePlanRefusedByGit(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.hook("pre-rebase", "echo not today >&2; exit 1")
	before := f.content()
	_, err := f.execute(context.Background(), f.preview(), append(f.picks(0)[:4], f.step(4, RebaseReword, "x"))...)
	if !isSubkind(err, ErrHookFailed) || f.inProgress().Active {
		t.Fatalf("err = %v", err)
	}
	f.sameContent(before, "a refused rebase must change nothing")
	if op := f.planOperation(); op.Status != GitOpFailed || op.RecoveryOID != "" {
		t.Fatalf("%+v", op)
	}
}

// A failing signature leaves the step's result staged; continuing has to redo
// that step instead of losing or melting it.
func TestRebasePlanSigningFailure(t *testing.T) {
	t.Parallel()
	for name, steps := range map[string]func(f *planFixture) []RebasePlanStep{
		"at a pick": func(f *planFixture) []RebasePlanStep {
			return append([]RebasePlanStep{f.step(1, RebasePick), f.step(0, RebasePick)}, f.picks(2)...)
		},
		"at a fixup": func(f *planFixture) []RebasePlanStep {
			return append([]RebasePlanStep{f.step(0, RebasePick, "add a"), f.step(1, RebaseSquash)}, f.picks(2)...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPlanFixture(t)
			signer := filepath.Join(t.TempDir(), "signer")
			install := func(script string) {
				if err := os.WriteFile(signer, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // Git has to run it.
					t.Fatal(err)
				}
			}
			install("exit 1")
			f.git("config", "commit.gpgSign", "true")
			f.git("config", "gpg.program", signer)
			if preview := f.preview(); !hasBlocker(preview.Warnings, "signing") {
				t.Fatalf("signing not announced: %+v", preview.Warnings)
			}
			res := f.mustExecute(DivergenceOutcomeNeedsReview, steps(f)...)
			if !res.InProgress.Active || !res.InProgress.CanContinue {
				t.Fatalf("stop: %+v", res.InProgress)
			}
			again := f.mustResume(DivergenceOutcomeNeedsReview)
			if again.InProgress.StepCurrent != res.InProgress.StepCurrent {
				t.Fatalf("failing again moved on: %+v", again.InProgress)
			}

			f.write("b.txt", "mine\n")
			if op := f.inProgress(); op.CanContinue || !hasBlocker(op.ContinueBlockers, "unstaged_changes") {
				t.Fatalf("unstaged edit ignored: %+v", op)
			}
			f.git("add", "b.txt")
			// Git 2.47 runs the step again, which would replace the edit. Git
			// 2.56 keeps the step stopped and commits what is staged.
			if op := f.inProgress(); op.CanContinue {
				f.mustResume(DivergenceOutcomeNeedsReview)
			} else if !hasBlocker(op.ContinueBlockers, "staged_changes") {
				t.Fatalf("staged edit: %+v", op)
			}
			if got := f.git("show", ":b.txt"); got != "mine" {
				t.Fatalf("staged edit was lost: %q", got)
			}
			f.resolve("one\n")

			install(`cat >/dev/null; printf '\n[GNUPG:] SIG_CREATED \n' >&2; echo signature`)
			f.mustResume(DivergenceOutcomeCompleted)
			if !strings.Contains(f.git("cat-file", "commit", "HEAD"), "gpgsig signature") {
				t.Fatal("result is not signed")
			}
			want := []string{byAuthor("add b\n\nWith a body.", 1), byAuthor("add a", 0)}
			if name == "at a fixup" {
				want = []string{byAuthor("add a", 0)}
			}
			f.wantHistory(append(want, byAuthor("nothing yet", 2), byAuthor("change b", 3), byAuthor("add e", 4))...)
		})
	}
}

// killOnce makes Git die at the given run of a hook.
func (f *planFixture) killOnce(hook, when string) {
	f.hook(hook, `n=$(cat .git/runs 2>/dev/null || echo 0); n=$((n+1)); echo $n >.git/runs; [ $n = `+when+` ] && kill -9 $PPID; exit 0`)
}

func TestRebasePlanKilledGit(t *testing.T) {
	t.Parallel()
	swap := func(f *planFixture) []RebasePlanStep {
		return append([]RebasePlanStep{f.step(1, RebasePick), f.step(0, RebasePick)}, f.picks(2)...)
	}
	swapped := []string{byAuthor("add b\n\nWith a body.", 1), byAuthor("add a", 0), byAuthor("nothing yet", 2), byAuthor("change b", 3), byAuthor("add e", 4)}
	tests := []struct {
		name  string
		hook  string
		when  string
		steps func(f *planFixture) []RebasePlanStep
		want  []string // nil: only aborting is possible
	}{
		{name: "before the first commit", hook: "prepare-commit-msg", when: "1", steps: swap, want: swapped},
		{name: "between commits", hook: "prepare-commit-msg", when: "2", steps: swap, want: swapped},
		{name: "before an empty commit", hook: "prepare-commit-msg", when: "3", steps: swap, want: swapped},
		{name: "after a commit", hook: "post-commit", when: "2", steps: swap, want: swapped},
		{name: "inside a fixup", hook: "prepare-commit-msg", when: "1", steps: func(f *planFixture) []RebasePlanStep {
			return append([]RebasePlanStep{f.step(0, RebasePick), f.step(1, RebaseFixup)}, f.picks(2)...)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlanFixture(t)
			before := f.content()
			f.killOnce(tt.hook, tt.when)
			res := f.mustExecute(DivergenceOutcomeNeedsReview, tt.steps(f)...)
			if _, err := os.Lstat(filepath.Join(f.dir, ".git", "index.lock")); err == nil {
				t.Fatal("fixture left an index lock")
			}
			if tt.want != nil {
				f.restart()
				f.mustResume(DivergenceOutcomeCompleted)
				f.wantHistory(tt.want...)
				return
			}
			if res.InProgress.CanContinue {
				t.Fatalf("continuing an unknown state: %+v", res.InProgress)
			}
			if _, err := f.abort(); err != nil {
				t.Fatal(err)
			}
			f.sameContent(before, "abort must restore everything")
		})
	}
}

func TestRebasePlanRestartReconcilesWithoutRepeating(t *testing.T) {
	t.Parallel()
	crash := func(string) bool { return false }
	reword := func(f *planFixture) []RebasePlanStep { return append(f.picks(0)[:4], f.step(4, RebaseReword, "new")) }
	conflict := func(f *planFixture) []RebasePlanStep {
		return f.conflictFirst(f.step(1, RebaseDrop), f.step(2, RebaseDrop), f.step(4, RebaseDrop), f.step(0, RebaseDrop))
	}
	tests := []struct {
		name  string
		hook  any
		steps func(f *planFixture) []RebasePlanStep
		want  string
	}{
		{name: "before Git", hook: beforeOperationGitHookKey{}, steps: reword, want: GitOpUncertain},
		{name: "after Git finished", hook: afterOperationGitHookKey{}, steps: reword, want: GitOpSucceeded},
		{name: "after Git stopped", hook: afterOperationGitHookKey{}, steps: conflict, want: GitOpNeedsReview},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlanFixture(t)
			old := f.head()
			preview := f.preview()
			if _, err := f.execute(context.WithValue(context.Background(), tt.hook, crash), preview, tt.steps(f)...); !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("err = %v", err)
			}
			head := f.head()
			f.restart()
			op := f.planOperation()
			if op.Status != tt.want || f.head() != head || f.git("rev-parse", op.RecoveryRef) != old || op.RecoveryOID != old {
				t.Fatalf("operation %+v, want %s", op, tt.want)
			}
			res, err := f.execute(context.Background(), preview, tt.steps(f)...)
			if unsure := tt.want == GitOpUncertain; unsure != isSubkind(err, ErrUncertain) || !unsure && (err != nil || res.OperationID != op.ID) || f.head() != head {
				t.Fatalf("retry: %+v %v", res, err)
			}
			if tt.want != GitOpNeedsReview {
				return
			}

			// The same for a continue the ledger never saw the end of.
			f.resolve("two\n")
			if _, err := f.s.ContinueOperation(context.WithValue(context.Background(), afterOperationGitHookKey{}, crash), ContinueOperationRequest{
				RepositoryID: f.repo, WorktreeID: f.tree, Kind: "rebase",
			}); !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("err = %v", err)
			}
			f.restart()
			if op := f.planOperation(); op.Status != GitOpSucceeded || op.ActualOID != f.head() || op.RecoveryCommand == "" {
				t.Fatalf("plan entry after continue: %+v", op)
			}
			f.wantHistory(byAuthor("change b", 3))
		})
	}
}

// A rebase started in a terminal keeps Git's own behaviour.
func TestTerminalRebaseIsNotTreatedAsPlan(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.git("switch", "-c", "other", f.base)
	f.write("b.txt", "other\n")
	f.git("add", ".")
	f.git("commit", "-m", "other b")
	f.git("switch", "main")
	_, _ = f.s.runGit(context.Background(), f.dir, nil, "rebase", "other")
	if op := f.inProgress(); !op.Active || op.Interactive || op.ConflictedCount != 1 {
		t.Fatalf("%+v", op)
	}
}

// Whatever Git call fails, the old commits must stay on the branch or be
// reachable from what the ledger reports, and no failure may look finished.
func TestRebasePlanFaultSweep(t *testing.T) {
	t.Parallel()
	sweepGitFaults(t, "rebase", func(t *testing.T, fault gitFault) []string {
		f := newPlanFixture(t)
		before := f.content()
		preview := f.preview()
		steps := append([]RebasePlanStep{f.step(1, RebasePick), f.step(0, RebaseReword, "new")}, f.picks(2)...)
		realGit := f.s.gitPath
		calls := injectGitFault(t, f.s, fault)
		res, err := f.execute(context.Background(), preview, steps...)
		seen := calls()
		f.s.gitPath = realGit

		op, recorded := onlyOperation(t, f.s, f.repo, f.tree)
		switch {
		case err == nil && res.InProgress.Active:
			t.Fatalf("stopped without a conflict: %+v", res)
		case err == nil:
			if f.git("rev-list", "--count", f.base+"..") != "5" || f.git("status", "--porcelain") != "" {
				t.Fatalf("claimed %s: %s", res.Outcome, f.history())
			}
			f.recover(res.RecoveryCommand)
			f.sameContent(before, "recovery")
		case errors.Is(err, ErrUncertain):
			if !recorded || op.Status != GitOpUncertain || f.git("rev-parse", op.RecoveryRef) != before["HEAD"] {
				t.Fatalf("uncertain without recovery: %+v", op)
			}
		default:
			f.sameContent(before, "failed plan ("+err.Error()+")")
			if recorded && op.Status != GitOpFailed {
				t.Fatalf("operation %+v after %v", op, err)
			}
		}
		return seen
	})
}
