package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The sweeps below run one workflow repeatedly, failing a different Git call
// each time, and check that no fault makes the service misreport where the
// user's uncommitted work is. Calls through ReadGit resolve git from PATH and
// stay outside the injection.

const precious = "PRECIOUS\n"

// gitFault selects the calls that exit 128 without reaching Git. The zero
// value injects nothing and only counts.
type gitFault struct {
	call       int
	persistent bool
}

func (f gitFault) String() string {
	if f.persistent {
		return fmt.Sprintf("from-call-%02d", f.call)
	}
	return fmt.Sprintf("call-%02d", f.call)
}

// injectGitFault replaces the service's Git with a counting wrapper and
// returns a reader for the argv of every call so far, in call order.
func injectGitFault(t *testing.T, s *Service, fault gitFault) func() []string {
	t.Helper()
	dir := t.TempDir()
	condition := "false"
	switch {
	case fault.call > 0 && fault.persistent:
		condition = fmt.Sprintf(`[ "$n" -ge %d ]`, fault.call)
	case fault.call > 0:
		condition = fmt.Sprintf(`[ "$n" -eq %d ]`, fault.call)
	}
	// Creating a numbered file under noclobber hands out call numbers
	// atomically, also for concurrent calls, without flock (absent on macOS).
	script := fmt.Sprintf(`#!/bin/sh
n=1
while ! (set -C; : > '%[1]s/'"$n") 2>/dev/null; do n=$((n+1)); done
printf '%%s ' "$@" > '%[1]s/'"$n"
if %[2]s; then echo 'fatal: injected fault' >&2; exit 128; fi
exec '%[3]s' "$@"
`, dir, condition, s.gitPath)
	wrapper := filepath.Join(t.TempDir(), "git")
	putFile(t, wrapper, script)
	if err := os.Chmod(wrapper, 0o700); err != nil {
		t.Fatal(err)
	}
	s.gitPath = wrapper
	return func() []string {
		t.Helper()
		var calls []string
		for n := 1; ; n++ {
			argv, err := os.ReadFile(filepath.Join(dir, fmt.Sprint(n)))
			if errors.Is(err, os.ErrNotExist) {
				return calls
			}
			if err != nil {
				t.Fatal(err)
			}
			calls = append(calls, string(argv))
		}
	}
}

// sweepGitFaults counts the calls of a fault-free run, which must contain
// mustCall, then runs the scenario once per call and fault mode.
func sweepGitFaults(t *testing.T, mustCall string, scenario func(t *testing.T, fault gitFault) (calls []string)) {
	t.Helper()
	calls := scenario(t, gitFault{})
	if !strings.Contains(strings.Join(calls, "\n"), mustCall) {
		t.Fatalf("fault-free run never called %q; the injection is not in effect: %q", mustCall, calls)
	}
	for n := range calls {
		for _, persistent := range []bool{false, true} {
			fault := gitFault{call: n + 1, persistent: persistent}
			t.Run(fault.String(), func(t *testing.T) {
				t.Parallel()
				seen := scenario(t, fault)
				if t.Failed() && len(seen) >= fault.call {
					t.Logf("failed Git call: %s", seen[fault.call-1])
				}
			})
		}
	}
}

// faultFixture commits "base", registers the repository and leaves precious
// uncommitted work in the tracked file.
func faultFixture(t *testing.T) (s *Service, repositoryID, worktreeID, dir string) {
	t.Helper()
	dir = initRepo(t)
	gitTest(t, dir, "branch", "feat/clean")
	s, _ = testService(t, t.TempDir(), dir)
	repo := registerTest(t, s, dir)
	putFile(t, filepath.Join(dir, "tracked"), precious)
	return s, repo.ID, repo.Worktrees[0].ID, dir
}

func readTracked(t *testing.T, dir string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, "tracked"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func onlyOperation(t *testing.T, s *Service, repositoryID, worktreeID string) (GitOperation, bool) {
	t.Helper()
	ops, err := s.ListGitOperations(repositoryID, worktreeID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) > 1 {
		t.Fatalf("expected at most one operation record, got %+v", ops)
	}
	if len(ops) == 0 {
		return GitOperation{}, false
	}
	return ops[0], true
}

func TestStashCreateFaultSweep(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	sweepGitFaults(t, "stash push", func(t *testing.T, fault gitFault) []string {
		ctx := context.Background()
		s, repositoryID, worktreeID, dir := faultFixture(t)
		preview, err := s.PreviewStashCreate(ctx, StashCreatePreviewRequest{RepositoryID: repositoryID, WorktreeID: worktreeID, Message: "wip"})
		if err != nil || preview.ConfirmationID == "" {
			t.Fatalf("preview: %+v, %v", preview, err)
		}
		calls := injectGitFault(t, s, fault)
		result, err := s.ExecuteStashCreate(ctx, ExecuteStashCreateRequest{
			RepositoryID: repositoryID, WorktreeID: worktreeID,
			ConfirmationID: preview.ConfirmationID, ClientRequestID: "stash-fault",
		})
		body := readTracked(t, dir)
		op, recorded := onlyOperation(t, s, repositoryID, worktreeID)
		if fault.call == 0 && err != nil {
			t.Fatalf("fault-free stash failed: %v", err)
		}
		switch {
		case err == nil:
			if body == precious || op.Status != GitOpSucceeded {
				t.Errorf("reported success with worktree %q and operation %+v", body, op)
			}
			if saved := gitTest(t, dir, "show", result.Entry.OID+":tracked"); saved != strings.TrimSpace(precious) {
				t.Errorf("reported stash holds %q", saved)
			}
		case body == precious:
			if errors.Is(err, ErrBlocked) {
				t.Errorf("a Git fault was reported as a user-side blocker: %v", err)
			}
			if recorded && op.Status != GitOpFailed {
				t.Errorf("work never left the worktree, operation = %+v", op)
			}
		default:
			// The work is only in the stash list now, so the caller must
			// learn that and the ledger must not call it a plain failure.
			if !errors.Is(err, ErrUncertain) || !strings.Contains(err.Error(), "贮藏列表") {
				t.Errorf("work moved into the stash, but the error says %q", err)
			}
			if op.Status != GitOpUncertain || op.Summary != err.Error() {
				t.Errorf("work moved into the stash, operation = %+v", op)
			}
		}
		return calls()
	})
}

func TestSmartCheckoutFaultSweep(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	sweepGitFaults(t, "stash push", func(t *testing.T, fault gitFault) []string {
		ctx := context.Background()
		s, repositoryID, worktreeID, dir := faultFixture(t)
		preview, err := s.PreviewSmartCheckout(ctx, SmartCheckoutPreviewRequest{
			RepositoryID: repositoryID, WorktreeID: worktreeID,
			Target: SwitchTarget{Kind: SwitchLocal, Branch: "feat/clean"},
		})
		if err != nil || preview.ConfirmationID == "" {
			t.Fatalf("preview: %+v, %v", preview, err)
		}
		calls := injectGitFault(t, s, fault)
		_, err = s.ExecuteSmartCheckout(ctx, ExecuteSmartCheckoutRequest{
			RepositoryID: repositoryID, WorktreeID: worktreeID,
			ConfirmationID: preview.ConfirmationID, ClientRequestID: "smart-fault",
		})
		if fault.call == 0 && err != nil {
			t.Fatalf("fault-free smart checkout failed: %v", err)
		}
		if readTracked(t, dir) == precious {
			return calls()
		}
		// Work that is not back in the worktree must be reachable from the
		// ledger: through a command that restores it, or the stash list.
		op, _ := onlyOperation(t, s, repositoryID, worktreeID)
		switch {
		case op.RecoveryOID != "":
			if op.RecoveryCommand != "git stash apply "+op.RecoveryOID {
				t.Errorf("recovery command does not match the stash: %+v", op)
			}
			if saved := gitTest(t, dir, "show", op.RecoveryOID+":tracked"); saved != strings.TrimSpace(precious) {
				t.Errorf("recovery stash holds %q", saved)
			}
		case op.Status == GitOpUncertain:
			if !strings.Contains(op.Summary, "贮藏列表") || !errors.Is(err, ErrUncertain) {
				t.Errorf("work moved into the stash without saying so: err=%v, operation=%+v", err, op)
			}
		default:
			t.Errorf("work left the worktree without a recovery path: err=%v, operation=%+v", err, op)
		}
		return calls()
	})
}

func TestResolveCommitReadOnlySeparatesMissingFromFailed(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	ctx := context.Background()
	dir := initRepo(t)
	head := gitTest(t, dir, "rev-parse", "HEAD")
	blob := gitTest(t, dir, "rev-parse", "HEAD:tracked")
	unborn := t.TempDir()
	gitTest(t, unborn, "init", "-b", "main")
	s, _ := testService(t, t.TempDir(), dir)

	for _, c := range []struct{ name, cwd, rev, want string }{
		{"commit", dir, "HEAD", head},
		{"missing ref", dir, "refs/stash", ""},
		{"unborn HEAD", unborn, "HEAD", ""},
		{"not a commit", dir, blob, ""},
		{"missing object", dir, strings.Repeat("d", 40), ""},
	} {
		if oid, err := s.resolveCommitReadOnly(ctx, c.cwd, c.rev); err != nil || oid != c.want {
			t.Errorf("%s: got (%q, %v), want (%q, nil)", c.name, oid, err, c.want)
		}
	}

	if _, err := s.resolveCommitReadOnly(ctx, t.TempDir(), "HEAD"); !errors.Is(err, ErrInternal) {
		t.Errorf("outside a repository: %v, want ErrInternal", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.resolveCommitReadOnly(cancelled, dir, "HEAD"); !errors.Is(err, ErrTimeout) {
		t.Errorf("cancelled: %v, want ErrTimeout", err)
	}
	s.gitPath = filepath.Join(t.TempDir(), "missing-git")
	if _, err := s.resolveCommitReadOnly(ctx, dir, "HEAD"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Git cannot start: %v, want ErrUnavailable", err)
	}
}

// A restart before the controlled stash exists must not claim the user's own
// top stash as this operation's work.
func TestSmartCheckoutReconcileIgnoresForeignStash(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	for _, interrupted := range []struct {
		name      string
		tagged    bool
		wantStash bool
		wantState string
	}{
		{name: "before the stash", wantState: GitOpUncertain},
		{name: "after the stash", tagged: true, wantStash: true, wantState: GitOpNeedsReview},
	} {
		t.Run(interrupted.name, func(t *testing.T) {
			t.Parallel()
			dir := initRepo(t)
			gitTest(t, dir, "branch", "feat/clean")
			putFile(t, filepath.Join(dir, "tracked"), "someone else's work\n")
			gitTest(t, dir, "stash", "push", "-m", "mine")
			state := t.TempDir()
			s, _ := testService(t, state, dir)
			repo := registerTest(t, s, dir)
			worktreeID := repo.Worktrees[0].ID
			putFile(t, filepath.Join(dir, "tracked"), precious)
			preview, err := s.PreviewSmartCheckout(context.Background(), SmartCheckoutPreviewRequest{
				RepositoryID: repo.ID, WorktreeID: worktreeID,
				Target: SwitchTarget{Kind: SwitchLocal, Branch: "feat/clean"},
			})
			if err != nil {
				t.Fatal(err)
			}
			crash := context.WithValue(context.Background(), beforeOperationGitHookKey{}, func(opID string) bool {
				if interrupted.tagged {
					gitTest(t, dir, "stash", "push", "-m", "webmux-smart-checkout:"+opID+" (main -> feat/clean)")
				}
				return false
			})
			if _, err := s.ExecuteSmartCheckout(crash, ExecuteSmartCheckoutRequest{
				RepositoryID: repo.ID, WorktreeID: worktreeID,
				ConfirmationID: preview.ConfirmationID, ClientRequestID: "crash",
			}); err == nil {
				t.Fatal("the simulated crash did not interrupt the operation")
			}
			s.Close()

			restarted, _ := testService(t, state, dir)
			op, _ := onlyOperation(t, restarted, repo.ID, worktreeID)
			want := ""
			if interrupted.wantStash {
				want = gitTest(t, dir, "rev-parse", "refs/stash")
			}
			if op.Status != interrupted.wantState || op.StashOID != want || op.RecoveryOID != want {
				t.Fatalf("want status %s and stash %q, got %+v", interrupted.wantState, want, op)
			}
		})
	}
}
