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
	dir := t.TempDir()
	h := heldHook{started: filepath.Join(dir, "started"), released: filepath.Join(dir, "released")}
	script := "#!/bin/sh\n: > '" + h.started + "'\n" +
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
			op, _ := onlyOperation(t, s2, repo.ID, wt)
			if op.Status != GitOpRunning || op.FinishedAt != nil || !strings.Contains(op.Summary, "仍在运行") {
				t.Fatalf("record while Git still runs: %+v", op)
			}
			if err := run(s2); !isSubkind(err, ErrUncertain) {
				t.Fatalf("replay while Git still runs: %v, want ErrUncertain", err)
			}
			if tc.want != GitOpFailed && tc.hook == "pre-commit" {
				if _, err := s2.PutCommitDraft(ctx, repo.ID, wt, PutCommitDraftRequest{Subject: "next message"}); err != nil {
					t.Fatal(err)
				}
			}

			hook.release(tc.verdict)
			id := op.ID
			eventually(t, "the record to settle", func() bool {
				op, _ = onlyOperation(t, s2, repo.ID, wt)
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
