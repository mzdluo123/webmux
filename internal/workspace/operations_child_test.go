package workspace

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"
)

// heldHook blocks one Git hook until release; a non-empty verdict fails it.
type heldHook struct{ started, released string }

func holdHook(t *testing.T, repo, name string) heldHook {
	t.Helper()
	if name == "reference-transaction" {
		return holdRefMove(t, repo, "refs/heads/main")
	}
	return holdHookWhen(t, repo, name, "true")
}

// holdRefMove blocks Git after it locked ref and before it moves it.
func holdRefMove(t *testing.T, repo, ref string) heldHook {
	t.Helper()
	return holdHookWhen(t, repo, "reference-transaction", `[ "$1" = prepared ] && grep -q ' `+ref+`$'`)
}

func holdHookWhen(t *testing.T, repo, name, condition string) heldHook {
	t.Helper()
	dir := t.TempDir()
	h := heldHook{started: filepath.Join(dir, "started"), released: filepath.Join(dir, "released")}
	script := "#!/bin/sh\n{ " + condition + "; } || exit 0\n: > '" + h.started + "'\n" +
		"while [ ! -e '" + h.released + "' ]; do sleep 0.05; done\n[ ! -s '" + h.released + "' ]\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.release("") })
	return h
}

func (h heldHook) release(verdict string) {
	next := h.released + ".next"
	if os.WriteFile(next, []byte(verdict), 0o600) == nil {
		_ = os.Rename(next, h.released)
	}
}

func (h heldHook) wait(t *testing.T) {
	t.Helper()
	eventually(t, "the hook to start", func() bool { _, err := os.Stat(h.started); return err == nil })
}

// waitRecorded also waits until the ledger names the held process: a server
// stopped before that cannot know later that Git still runs.
func (h heldHook) waitRecorded(t *testing.T, s *Service, repositoryID string) {
	t.Helper()
	h.wait(t)
	eventually(t, "the Git process to be recorded", func() bool {
		list, err := s.ListGitOperations(repositoryID, "", 1)
		return err == nil && len(list) == 1 && list[0].GitChild != nil && list[0].GitChild.running()
	})
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func topicBranch(t *testing.T, dir string) {
	t.Helper()
	gitTest(t, dir, "checkout", "-q", "-b", "topic")
	putFile(t, filepath.Join(dir, "topic.txt"), "topic\n")
	gitTest(t, dir, "add", "topic.txt")
	gitTest(t, dir, "commit", "-m", "topic")
	gitTest(t, dir, "checkout", "-q", "main")
	putFile(t, filepath.Join(dir, "main.txt"), "main\n")
	gitTest(t, dir, "add", "main.txt")
	gitTest(t, dir, "commit", "-m", "main")
}

// The Git child outlives the server (systemd stops only the main process). Its
// record stays open until the child exits and then reports what really happened.
func TestOperationsWaitForGitThatOutlivesRestart(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	if goruntime.GOOS == "windows" {
		t.Skip("Windows ends Git children together with the server")
	}
	divergence := func(preview func(*Service, context.Context, DivergencePreviewRequest) (DivergencePreview, error),
		execute func(*Service, context.Context, ExecuteDivergenceRequest) (DivergenceResult, error),
	) func(*testing.T, context.Context, *Service, Repository, string) func(*Service) error {
		return func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
			topicBranch(t, dir)
			wt := repo.Worktrees[0].ID
			p, err := preview(s, ctx, DivergencePreviewRequest{RepositoryID: repo.ID, WorktreeID: wt, RefKind: "local", RefName: "topic"})
			if err != nil {
				t.Fatal(err)
			}
			return func(s *Service) error {
				_, err := execute(s, ctx, ExecuteDivergenceRequest{RepositoryID: repo.ID, WorktreeID: wt, ConfirmationID: p.ConfirmationID, ClientRequestID: "held"})
				return err
			}
		}
	}
	commit := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		putFile(t, filepath.Join(dir, "held.txt"), "held\n")
		gitTest(t, dir, "add", "held.txt")
		wt := repo.Worktrees[0].ID
		p, err := s.PreviewCommit(ctx, repo.ID, wt)
		if err != nil {
			t.Fatal(err)
		}
		return func(s *Service) error {
			res, err := s.ExecuteCommit(ctx, ExecuteCommitRequest{RepositoryID: repo.ID, WorktreeID: wt, ConfirmationID: p.ConfirmationID, ClientRequestID: "held", Message: "feat: held"})
			if err == nil && res.Outcome == CommitOutcomeUncertain {
				return problemf(ErrUncertain, "uncertain outcome")
			}
			return err
		}
	}
	switchTopic := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		topicBranch(t, dir)
		wt := repo.Worktrees[0].ID
		p, err := s.PreviewSwitch(ctx, repo.ID, wt, SwitchTarget{Kind: SwitchLocal, Branch: "topic"})
		if err != nil {
			t.Fatal(err)
		}
		return func(s *Service) error {
			_, err := s.SwitchWorktreeResult(ctx, repo.ID, wt, SwitchRequest{ConfirmationID: p.ConfirmationID, ClientRequestID: "held"})
			return err
		}
	}
	push := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		remote := filepath.Join(t.TempDir(), "origin.git")
		gitTest(t, dir, "init", "--bare", "-b", "main", remote)
		gitTest(t, dir, "remote", "add", "origin", remote)
		gitTest(t, dir, "push", "--no-verify", "-u", "origin", "main")
		putFile(t, filepath.Join(dir, "push.txt"), "push\n")
		gitTest(t, dir, "add", "push.txt")
		gitTest(t, dir, "commit", "-m", "to push")
		p, err := s.PreviewPush(ctx, repo.ID, "main", "", "")
		if err != nil {
			t.Fatal(err)
		}
		return func(s *Service) error {
			_, err := s.Push(ctx, repo.ID, PushRequest{ConfirmationID: p.ConfirmationID, WorktreeID: repo.Worktrees[0].ID, ClientRequestID: "held"})
			return err
		}
	}
	smartCheckout := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		topicBranch(t, dir)
		putFile(t, filepath.Join(dir, "tracked"), "precious\n")
		wt := repo.Worktrees[0].ID
		p, err := s.PreviewSmartCheckout(ctx, SmartCheckoutPreviewRequest{RepositoryID: repo.ID, WorktreeID: wt, Target: SwitchTarget{Kind: SwitchLocal, Branch: "topic"}})
		if err != nil {
			t.Fatal(err)
		}
		ctx = context.WithValue(ctx, smartCheckoutFaultHookKey{}, smartCheckoutFaultHooks{
			afterSwitch: func(string, string) error { return errors.New("server stopped") },
		})
		return func(s *Service) error {
			_, err := s.ExecuteSmartCheckout(ctx, ExecuteSmartCheckoutRequest{RepositoryID: repo.ID, WorktreeID: wt, ConfirmationID: p.ConfirmationID, ClientRequestID: "held"})
			return err
		}
	}
	reset := func(mode string) func(*testing.T, context.Context, *Service, Repository, string) func(*Service) error {
		return func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
			putFile(t, filepath.Join(dir, "reset.txt"), "reset\n")
			gitTest(t, dir, "add", "reset.txt")
			gitTest(t, dir, "commit", "-m", "to reset")
			wt := repo.Worktrees[0].ID
			p, err := s.PreviewReset(ctx, ResetPreviewRequest{RepositoryID: repo.ID, WorktreeID: wt, TargetOID: gitTest(t, dir, "rev-parse", "HEAD^"), Mode: mode})
			if err != nil {
				t.Fatal(err)
			}
			ctx = context.WithValue(ctx, afterResetMoveHookKey{}, func(string) bool { return false })
			return func(s *Service) error {
				_, err := s.ExecuteReset(ctx, ExecuteResetRequest{
					RepositoryID: repo.ID, WorktreeID: wt, ConfirmationID: p.ConfirmationID, ClientRequestID: "held", AcknowledgeHard: true,
				})
				return err
			}
		}
	}
	rebasePlan := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		base := gitTest(t, dir, "rev-parse", "HEAD")
		gitTest(t, dir, "commit", "--allow-empty", "-m", "to reword")
		wt := repo.Worktrees[0].ID
		p, err := s.PreviewRebasePlan(ctx, RebasePlanPreviewRequest{RepositoryID: repo.ID, WorktreeID: wt, BaseOID: base})
		if err != nil {
			t.Fatal(err)
		}
		steps := []RebasePlanStep{{OID: gitTest(t, dir, "rev-parse", "HEAD"), Action: RebaseReword, Message: "reworded"}}
		return func(s *Service) error {
			_, err := s.ExecuteRebasePlan(ctx, ExecuteRebasePlanRequest{RepositoryID: repo.ID, WorktreeID: wt, ConfirmationID: p.ConfirmationID, ClientRequestID: "held", Steps: steps})
			return err
		}
	}
	published := func(t *testing.T, dir string) {
		remote := filepath.Join(t.TempDir(), "origin.git")
		gitTest(t, dir, "init", "--bare", "-b", "main", remote)
		gitTest(t, dir, "remote", "add", "origin", remote)
		gitTest(t, dir, "checkout", "-q", "-b", "feat/x")
		gitTest(t, dir, "push", "-q", "-u", "origin", "feat/x")
	}
	remoteResult := func(res RemoteUpdateResult, err error) error {
		if err == nil && res.Outcome == RemoteUpdateUncertain {
			return problemf(ErrUncertain, "uncertain outcome")
		}
		return err
	}
	forcePush := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		published(t, dir)
		gitTest(t, dir, "commit", "--amend", "--allow-empty", "-m", "rewritten")
		p, err := s.PreviewForcePush(ctx, repo.ID, "feat/x")
		if err != nil {
			t.Fatal(err)
		}
		return func(s *Service) error {
			return remoteResult(s.ForcePush(ctx, ForcePushRequest{RepositoryID: repo.ID, ConfirmationID: p.ConfirmationID, ClientRequestID: "held", AcknowledgeReplaced: true, AcknowledgeUnknown: true}))
		}
	}
	remoteDelete := func(t *testing.T, ctx context.Context, s *Service, repo Repository, dir string) func(*Service) error {
		published(t, dir)
		p, err := s.PreviewRemoteBranchDelete(ctx, repo.ID, "refs/remotes/origin/feat/x")
		if err != nil {
			t.Fatal(err)
		}
		return func(s *Service) error {
			return remoteResult(s.DeleteRemoteBranch(ctx, RemoteBranchDeleteRequest{RepositoryID: repo.ID, ConfirmationID: p.ConfirmationID, ClientRequestID: "held", AcknowledgeDelete: true, AcknowledgeUnmerged: true}))
		}
	}

	for _, tc := range []struct {
		name, hook, verdict, want string
		start                     func(*testing.T, context.Context, *Service, Repository, string) func(*Service) error
	}{
		{"commit lands", "pre-commit", "", GitOpSucceeded, commit},
		{"commit refused by its hook", "pre-commit", "refuse", GitOpFailed, commit},
		{"merge lands", "pre-merge-commit", "", GitOpSucceeded, divergence((*Service).PreviewMerge, (*Service).ExecuteMerge)},
		{"rebase lands", "pre-rebase", "", GitOpSucceeded, divergence((*Service).PreviewRebase, (*Service).ExecuteRebase)},
		{"rebase refused by its hook", "pre-rebase", "refuse", GitOpFailed, divergence((*Service).PreviewRebase, (*Service).ExecuteRebase)},
		{"push lands", "pre-push", "", GitOpSucceeded, push},
		{"switch finishes", "post-checkout", "", GitOpSucceeded, switchTopic},
		{"smart checkout stops after its switch", "post-checkout", "", GitOpNeedsReview, smartCheckout},
		{"soft reset lands", "reference-transaction", "", GitOpSucceeded, reset(ResetSoft)},
		{"hard reset stops after moving the branch", "reference-transaction", "", GitOpNeedsReview, reset(ResetHard)},
		{"reset refused by its hook", "reference-transaction", "refuse", GitOpFailed, reset(ResetHard)},
		{"rebase plan lands", "pre-rebase", "", GitOpSucceeded, rebasePlan},
		{"rebase plan refused by its hook", "pre-rebase", "refuse", GitOpFailed, rebasePlan},
		{"force push lands", "pre-push", "", GitOpSucceeded, forcePush},
		{"force push refused by its hook", "pre-push", "refuse", GitOpUncertain, forcePush},
		{"remote branch deletion lands", "pre-push", "", GitOpSucceeded, remoteDelete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := initRepo(t)
			state := t.TempDir()
			s1, _ := testService(t, state, dir)
			repo := registerTest(t, s1, dir)
			wt := repo.Worktrees[0].ID
			// The crash hook keeps the first server from reacting to Git's exit.
			ctx := context.WithValue(context.Background(), afterOperationGitHookKey{}, func(string) bool { return false })
			run := tc.start(t, ctx, s1, repo, dir)
			head := gitTest(t, dir, "rev-parse", "HEAD")
			hook := holdHook(t, dir, tc.hook)
			done := make(chan struct{})
			go func() { defer close(done); _ = run(s1) }()
			t.Cleanup(func() { hook.release(""); <-done })
			hook.waitRecorded(t, s1, repo.ID)
			s1.Close()

			s2, _ := testService(t, state, dir)
			op, _ := onlyOperation(t, s2, repo.ID, "")
			if op.Status != GitOpRunning || op.FinishedAt != nil || !strings.Contains(op.Summary, "仍在运行") {
				t.Fatalf("record while Git still runs: %+v", op)
			}
			if err := run(s2); !isSubkind(err, ErrUncertain) {
				t.Fatalf("replay while Git still runs: %v, want ErrUncertain", err)
			}
			if tc.hook != "pre-push" {
				blocked, err := s2.PreviewReset(ctx, ResetPreviewRequest{RepositoryID: repo.ID, WorktreeID: wt, TargetOID: head, Mode: ResetHard})
				if err != nil || !hasIssue(blocked.Blockers, "git_running") {
					t.Fatalf("reset beside a running Git command: %+v %v", blocked.Blockers, err)
				}
				plan, err := s2.PreviewRebasePlan(ctx, RebasePlanPreviewRequest{RepositoryID: repo.ID, WorktreeID: wt, BaseOID: head})
				if err != nil || !hasIssue(plan.Blockers, "git_running") {
					t.Fatalf("rebase plan beside a running Git command: %+v %v", plan.Blockers, err)
				}
			}
			if tc.want != GitOpFailed && tc.hook == "pre-commit" {
				if _, err := s2.PutCommitDraft(ctx, repo.ID, wt, PutCommitDraftRequest{Subject: "next message"}); err != nil {
					t.Fatal(err)
				}
			}

			hook.release(tc.verdict)
			id := op.ID
			eventually(t, "the record to settle", func() bool {
				op, _ = onlyOperation(t, s2, repo.ID, "")
				return isTerminalOpStatus(op.Status)
			})
			if op.ID != id || op.Status != tc.want || op.FinishedAt == nil || op.GitChild != nil {
				t.Fatalf("settled record: %+v, want %s", op, tc.want)
			}
			now := gitTest(t, dir, "rev-parse", "HEAD")
			if tc.want == GitOpFailed && now != head {
				t.Fatalf("record says nothing happened, but HEAD moved from %s to %s", head, now)
			}
			if tc.want == GitOpSucceeded && op.ActualOID != "" && op.ActualOID != now {
				t.Fatalf("record names %s, HEAD is %s", op.ActualOID, now)
			}
			if tc.want == GitOpSucceeded && tc.hook == "pre-commit" {
				if got := gitTest(t, dir, "rev-list", "--count", head+"..HEAD"); got != "1" {
					t.Fatalf("%s new commits, want 1", got)
				}
				if draft, err := s2.GetCommitDraft(ctx, repo.ID, wt); err != nil || draft.Subject != "next message" {
					t.Fatalf("draft written after the restart: %+v %v", draft, err)
				}
			}
		})
	}
}

func TestCloseStopsWaitingForGit(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	dir := initRepo(t)
	state := t.TempDir()
	s1, _ := testService(t, state, dir)
	repo := registerTest(t, s1, dir)
	child := exec.Command("git", "-C", dir, "cat-file", "--batch")
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = child.Wait() })
	if err := s1.recordOperationStart(GitOperation{
		ID: "held", RepositoryID: repo.ID, WorktreeID: repo.Worktrees[0].ID, Kind: GitOpFetch, Status: GitOpRunning, StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	(&gitChildTracker{service: s1, opID: "held"}).remember(child.Process.Pid)
	s1.Close()

	for range 2 {
		s, _ := testService(t, state, dir)
		op, err := s.GetGitOperation(repo.ID, "held")
		if err != nil || op.Status != GitOpRunning || op.GitChild == nil {
			t.Fatalf("record while Git still runs: %+v %v", op, err)
		}
		closed := make(chan struct{})
		go func() { s.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Fatal("Close waits for the surviving Git process")
		}
	}
}

func TestGitChildIdentity(t *testing.T) {
	t.Parallel()
	self := gitChild{PID: os.Getpid()}
	if self.running() {
		t.Fatal("a process that had exited before it was identified counts as running")
	}
	self.Start = "another start"
	if self.running() {
		t.Fatal("a reused PID counts as the recorded process")
	}
	if got := operationIDFromReflogTag("webmux-merge:0a1b"); got != "0a1b" {
		t.Fatalf("operation ID %q", got)
	}
}

// Git dies on its broken output pipe after moving HEAD but before removing
// MERGE_HEAD. Aborting clears that state and keeps the merge commit.
func TestReconcileReportsMergeThatLandedWithoutCleanup(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	dir := initRepo(t)
	state := t.TempDir()
	s1, _ := testService(t, state, dir)
	repo := registerTest(t, s1, dir)
	wt := repo.Worktrees[0]
	topicBranch(t, dir)
	before := gitTest(t, dir, "rev-parse", "HEAD")
	topic := gitTest(t, dir, "rev-parse", "topic")
	if err := s1.recordOperationStart(GitOperation{
		ID: "landed", RepositoryID: repo.ID, WorktreeID: wt.ID, Kind: GitOpMerge, Status: GitOpRunning, StartedAt: time.Now().UTC(),
		GitChild: &gitChild{PID: os.Getpid()},
		Preview:  GitOperationPreview{WorktreePath: wt.Path, Branch: "main", HeadOID: before},
	}); err != nil {
		t.Fatal(err)
	}
	s1.Close()
	merge := gitTest(t, dir, "commit-tree", "-p", before, "-p", topic, "-m", "merge", "HEAD^{tree}")
	gitTest(t, dir, "update-ref", "-m", "webmux-merge:landed: Merge made", "HEAD", merge)
	putFile(t, filepath.Join(dir, ".git", "MERGE_HEAD"), topic+"\n")

	s2, _ := testService(t, state, dir)
	op, err := s2.GetGitOperation(repo.ID, "landed")
	if err != nil || op.Status != GitOpNeedsReview || op.ActualOID != merge || !strings.Contains(op.Summary, "已写入") {
		t.Fatalf("got %+v %v", op, err)
	}
	gitTest(t, dir, "merge", "--abort")
	if head := gitTest(t, dir, "rev-parse", "HEAD"); head != merge {
		t.Fatalf("aborting moved HEAD to %s", head)
	}
}

// A plan waits in its own entry while a continue or an abort works on it, so
// settling that one after a restart has to settle the plan as well.
func TestRebasePlanSettlesWithTheGitThatOutlivesRestart(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS == "windows" {
		t.Skip("Windows ends Git children together with the server")
	}
	for name, tc := range map[string]struct {
		kind, ref, want string
	}{
		"continue": {GitOpContinue, "refs/heads/main", GitOpSucceeded},
		"abort":    {GitOpAbort, "HEAD", GitOpFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPlanFixture(t)
			old := f.head()
			f.mustExecute(DivergenceOutcomeConflicted, f.conflictFirst(f.step(1, RebaseDrop), f.step(2, RebaseDrop), f.step(4, RebaseDrop), f.step(0, RebaseDrop))...)
			f.resolve("two\n")
			ctx := context.WithValue(context.Background(), afterOperationGitHookKey{}, func(string) bool { return false })
			s1 := f.s
			run := func() error {
				_, err := s1.ContinueOperation(ctx, ContinueOperationRequest{RepositoryID: f.repo, WorktreeID: f.tree, Kind: "rebase"})
				return err
			}
			if tc.kind == GitOpAbort {
				preview, err := s1.PreviewAbortOperation(ctx, f.repo, f.tree)
				if err != nil || preview.ConfirmationID == "" {
					t.Fatalf("abort preview: %+v %v", preview.Blockers, err)
				}
				run = func() error {
					_, err := s1.AbortOperation(ctx, ExecuteAbortOperationRequest{RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: preview.ConfirmationID})
					return err
				}
			}
			hook := holdRefMove(t, f.dir, tc.ref)
			done := make(chan struct{})
			go func() { defer close(done); _ = run() }()
			t.Cleanup(func() { hook.release(""); <-done })
			hook.waitRecorded(t, s1, f.repo)
			f.restart()

			if op := f.planOperation(); op.Status != GitOpNeedsReview {
				t.Fatalf("plan while Git still runs: %+v", op)
			}
			if state := f.inProgress(); state.Active && (state.CanContinue || !hasIssue(state.ContinueBlockers, "git_running")) {
				t.Fatalf("continue offered beside a running Git command: %+v", state)
			}
			if preview, err := f.s.PreviewAbortOperation(context.Background(), f.repo, f.tree); err == nil && !hasIssue(preview.Blockers, "git_running") {
				t.Fatalf("abort offered beside a running Git command: %+v", preview)
			}

			hook.release("")
			eventually(t, "the operation to settle", func() bool {
				list, err := f.s.ListGitOperations(f.repo, f.tree, 50)
				return err == nil && len(list) == 2 && list[0].Kind == tc.kind && isTerminalOpStatus(list[0].Status)
			})
			op := f.planOperation()
			if op.Status != tc.want || (op.RecoveryCommand != "") != (tc.kind == GitOpContinue) {
				t.Fatalf("plan entry: %+v, want %s", op, tc.want)
			}
			if tc.kind == GitOpAbort && (op.FailureKind != "aborted" || f.head() != old) {
				t.Fatalf("aborted plan: %+v, HEAD %s", op, f.head())
			}
			if tc.kind == GitOpContinue && op.ActualOID != f.head() {
				t.Fatalf("plan names %s, HEAD is %s", op.ActualOID, f.head())
			}
		})
	}
}
