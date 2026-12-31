package workspace

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/sessioncreate"
)

const undoneMessage = "feat: second\n\nWhy it changed.\nMore detail."

// resetFixture has two commits on main: "first" holds a.txt=1 and keep.txt,
// "second" changes a.txt to 2 and adds b.txt.
type resetFixture struct {
	t          *testing.T
	s          *Service
	dir        string
	state      string
	repo, tree string
	first      string
	second     string
}

func newResetFixture(t *testing.T) *resetFixture {
	t.Helper()
	isolateGit(t)
	f := &resetFixture{t: t, dir: initRepo(t), state: t.TempDir()}
	f.write("a.txt", "1\n")
	f.write("keep.txt", "keep\n")
	f.git("add", ".")
	f.git("commit", "-m", "feat: first")
	f.first = f.head()
	f.write("a.txt", "2\n")
	f.write("b.txt", "b\n")
	f.git("add", ".")
	f.git("commit", "-m", undoneMessage)
	f.second = f.head()
	f.s, _ = testService(t, f.state, f.dir)
	repo := registerTest(t, f.s, f.dir)
	f.repo, f.tree = repo.ID, repo.Worktrees[0].ID
	return f
}

func (f *resetFixture) git(args ...string) string {
	f.t.Helper()
	return gitTest(f.t, f.dir, args...)
}

func (f *resetFixture) head() string { f.t.Helper(); return f.git("rev-parse", "HEAD") }

func (f *resetFixture) write(name, content string) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	putFile(f.t, path, content)
}

// dirty leaves one staged, one partially staged, one unstaged and one
// untracked change.
func (f *resetFixture) dirty() {
	f.t.Helper()
	f.write("staged.txt", "staged\n")
	f.write("a.txt", "2 staged\n")
	f.git("add", "staged.txt", "a.txt")
	f.write("a.txt", "2 staged\n2 unstaged\n")
	f.write("keep.txt", "keep unstaged\n")
	f.write("untracked.txt", "untracked\n")
}

// content is everything a user could lose: HEAD, the index and all files.
func (f *resetFixture) content() map[string]string {
	f.t.Helper()
	out := map[string]string{"HEAD": f.head(), "branch": f.git("symbolic-ref", "HEAD"), "index": f.git("ls-files", "-s")}
	err := filepath.WalkDir(f.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(f.dir, path)
		out["file "+rel] = string(data)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *resetFixture) sameContent(want map[string]string, when string) {
	f.t.Helper()
	if got := f.content(); !maps.Equal(got, want) {
		f.t.Fatalf("%s:\n got %q\nwant %q", when, got, want)
	}
}

func (f *resetFixture) recover(command string) {
	f.t.Helper()
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = f.dir
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := session.RunCommand(cmd); err != nil {
		f.t.Fatalf("recovery command %q: %v\n%s", command, err, output.String())
	}
}

func (f *resetFixture) previewUndo() ResetPreview {
	f.t.Helper()
	preview, err := f.s.PreviewUndoCommit(context.Background(), UndoCommitPreviewRequest{RepositoryID: f.repo, WorktreeID: f.tree})
	if err != nil {
		f.t.Fatal(err)
	}
	return preview
}

func (f *resetFixture) previewReset(target, mode string) ResetPreview {
	f.t.Helper()
	preview, err := f.s.PreviewReset(context.Background(), ResetPreviewRequest{RepositoryID: f.repo, WorktreeID: f.tree, TargetOID: target, Mode: mode})
	if err != nil {
		f.t.Fatal(err)
	}
	return preview
}

func (f *resetFixture) undo(ctx context.Context, preview ResetPreview, edit func(*ExecuteUndoCommitRequest)) (ResetResult, error) {
	f.t.Helper()
	if len(preview.Blockers) > 0 {
		f.t.Fatalf("undo blocked: %+v", preview.Blockers)
	}
	req := ExecuteUndoCommitRequest{RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: preview.ConfirmationID, ClientRequestID: "undo-1"}
	if edit != nil {
		edit(&req)
	}
	return f.s.ExecuteUndoCommit(ctx, req)
}

func (f *resetFixture) reset(ctx context.Context, preview ResetPreview) (ResetResult, error) {
	f.t.Helper()
	if len(preview.Blockers) > 0 {
		f.t.Fatalf("reset blocked: %+v", preview.Blockers)
	}
	return f.s.ExecuteReset(ctx, ExecuteResetRequest{
		RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: preview.ConfirmationID, ClientRequestID: "reset-1",
		AcknowledgeHard: preview.Mode == ResetHard,
	})
}

func (f *resetFixture) operation() GitOperation {
	f.t.Helper()
	op, ok := onlyOperation(f.t, f.s, f.repo, f.tree)
	if !ok {
		f.t.Fatal("no operation recorded")
	}
	return op
}

func (f *resetFixture) draft() CommitDraft {
	f.t.Helper()
	draft, err := f.s.GetCommitDraft(context.Background(), f.repo, f.tree)
	if err != nil {
		f.t.Fatal(err)
	}
	return draft
}

func TestUndoCommitKeepsContentRestoresMessageAndCanBeRecovered(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	f.dirty()
	before := f.content()

	preview := f.previewUndo()
	if preview.HeadOID != f.second || preview.TargetOID != f.first || preview.Mode != ResetSoft ||
		preview.Leaving.Total != 1 || preview.Leaving.Pushed != 0 || preview.Push.State != PushNoRemote ||
		preview.Draft == nil || preview.Draft.State != UndoDraftEmpty || preview.Draft.Message != undoneMessage {
		t.Fatalf("preview %+v draft %+v", preview, preview.Draft)
	}
	res, err := f.undo(context.Background(), preview, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := maps.Clone(before)
	want["HEAD"] = f.first
	f.sameContent(want, "undo must only move the branch")
	if res.Outcome != ResetOutcomeCompleted || res.HeadOID != f.first || res.PreviousHeadOID != f.second || res.DraftOutcome != DraftOutcomeRestored {
		t.Fatalf("result %+v", res)
	}
	if draft := f.draft(); draft.Subject != "feat: second" || draft.Body != "Why it changed.\nMore detail." {
		t.Fatalf("draft %+v", draft)
	}
	if got := f.git("rev-parse", res.RecoveryRef); got != f.second || f.git("rev-parse", "ORIG_HEAD") != f.second {
		t.Fatalf("recovery ref %s at %s", res.RecoveryRef, got)
	}
	op := f.operation()
	if op.ID != res.OperationID || op.Status != GitOpSucceeded || op.RecoveryRef != res.RecoveryRef || op.RecoveryOID != f.second || op.RecoveryCommand != res.RecoveryCommand {
		t.Fatalf("operation %+v", op)
	}

	replay, err := f.undo(context.Background(), preview, nil)
	if err != nil || replay.OperationID != res.OperationID || replay.DraftOutcome != DraftOutcomeRestored || replay.CommitMessage != undoneMessage || f.head() != f.first {
		t.Fatalf("retry repeated the undo: %+v %v head %s", replay, err, f.head())
	}

	f.recover(res.RecoveryCommand)
	f.sameContent(before, "recovery command")
}

func TestUndoCommitRefusesUnsafeStates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(f *resetFixture)
		want  string
	}{
		{"root commit", func(f *resetFixture) {
			f.git("checkout", "--orphan", "fresh")
			f.git("commit", "-m", "root")
		}, "root_commit"},
		{"merge commit", func(f *resetFixture) {
			f.git("checkout", "-b", "side", f.first)
			f.write("side.txt", "side\n")
			f.git("add", ".")
			f.git("commit", "-m", "side")
			f.git("checkout", "main")
			f.git("merge", "--no-ff", "--no-edit", "side")
		}, "merge_commit"},
		{"detached HEAD", func(f *resetFixture) { f.git("checkout", "--detach") }, "detached_head"},
		{"unborn branch", func(f *resetFixture) { f.git("checkout", "--orphan", "fresh") }, "unborn_head"},
		{"operation in progress", func(f *resetFixture) {
			f.git("checkout", "-b", "side", f.first)
			f.write("side.txt", "side\n")
			f.git("add", ".")
			f.git("commit", "-m", "side")
			f.git("merge", "--no-commit", "--no-ff", "main")
		}, "operation_in_progress"},
		{"branch checked out elsewhere", func(f *resetFixture) {
			f.git("worktree", "add", "--force", filepath.Join(f.t.TempDir(), "other"), "main")
		}, "branch_checked_out"},
		{"index locked", func(f *resetFixture) { f.write(".git/index.lock", "") }, "locked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			tt.setup(f)
			preview := f.previewUndo()
			if preview.ConfirmationID != "" || !slices.Contains(issueCodes(preview.Blockers), tt.want) {
				t.Fatalf("blockers %+v, want %s", preview.Blockers, tt.want)
			}
		})
	}
}

func TestUndoPushedCommitNeedsAcknowledgementAndLeavesOthersAlone(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	f.git("init", "--bare", remote)
	f.git("remote", "add", "origin", remote)
	f.git("push", "origin", "main")
	f.git("branch", "backup")

	preview := f.previewUndo()
	if preview.Leaving.Pushed != 1 || !preview.Leaving.Items[0].Pushed || preview.Push.State != PushPushed ||
		!slices.Equal(preview.Push.Branches, []string{"origin/main"}) || !slices.Equal(preview.OtherBranches, []string{"backup"}) {
		t.Fatalf("preview %+v", preview)
	}
	if codes := issueCodes(preview.Warnings); !slices.Contains(codes, "pushed") || !slices.Contains(codes, "other_branches") {
		t.Fatalf("warnings %v", codes)
	}
	if _, err := f.undo(context.Background(), preview, nil); !errors.Is(err, ErrBlocked) || f.head() != f.second {
		t.Fatalf("unacknowledged undo: %v, head %s", err, f.head())
	}
	res, err := f.undo(context.Background(), f.previewUndo(), func(req *ExecuteUndoCommitRequest) { req.AcknowledgePushed = true })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Summary, "远端") || f.head() != f.first {
		t.Fatalf("summary %q head %s", res.Summary, f.head())
	}
	for _, ref := range []string{"refs/heads/backup", "refs/remotes/origin/main"} {
		if got := f.git("rev-parse", ref); got != f.second {
			t.Fatalf("%s moved to %s", ref, got)
		}
	}
	if got := gitTest(t, remote, "rev-parse", "main"); got != f.second {
		t.Fatalf("remote moved to %s", got)
	}
}

func TestResetCountsOnlyThePushedCommitsThatLeave(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	f.git("init", "--bare", remote)
	f.git("remote", "add", "origin", remote)
	f.git("push", "origin", "main")
	f.git("commit", "--allow-empty", "-m", "local only")

	preview := f.previewReset(f.first, ResetSoft)
	if preview.Leaving.Total != 2 || preview.Leaving.Pushed != 1 || preview.Leaving.Items[0].Pushed || !preview.Leaving.Items[1].Pushed ||
		!slices.Equal(preview.Push.Branches, []string{"origin/main"}) {
		t.Fatalf("leaving %+v push %+v", preview.Leaving, preview.Push)
	}
}

func TestResetTellsWhetherTheUpstreamWillDiverge(t *testing.T) {
	t.Parallel()
	const behind, diverged = "只会落后于 origin/main，普通拉取或快进会把这些提交带回来", "与 origin/main 分叉，普通推送会被拒绝"
	for _, tc := range []struct {
		name    string
		setup   func(*resetFixture)
		preview func(*resetFixture) ResetPreview
		want    string
	}{
		{"undo", nil, (*resetFixture).previewUndo, behind},
		{"reset to an ancestor", nil, func(f *resetFixture) ResetPreview { return f.previewReset(f.first, ResetMixed) }, behind},
		{"upstream has newer commits", func(f *resetFixture) {
			f.git("commit", "--allow-empty", "-m", "third")
			f.git("push", "origin", "main")
			f.git("reset", "--hard", f.second)
		}, (*resetFixture).previewUndo, behind},
		{"target has its own commit", func(f *resetFixture) {
			f.git("tag", "other", f.git("commit-tree", "-p", f.first, "-m", "other", f.first+"^{tree}"))
		}, func(f *resetFixture) ResetPreview {
			return f.previewReset(f.git("rev-parse", "other"), ResetMixed)
		}, diverged},
		{"no upstream", func(f *resetFixture) { f.git("branch", "--unset-upstream") }, (*resetFixture).previewUndo, ""},
		{"upstream gone", func(f *resetFixture) {
			f.git("push", "origin", "main:kept")
			f.git("update-ref", "-d", "refs/remotes/origin/main")
		}, (*resetFixture).previewUndo, ""},
		{"pushed only elsewhere", func(f *resetFixture) {
			f.git("push", "origin", "main:kept")
			f.git("push", "--force", "origin", f.first+":main")
		}, (*resetFixture).previewUndo, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			remote := filepath.Join(t.TempDir(), "remote.git")
			f.git("init", "--bare", remote)
			f.git("remote", "add", "origin", remote)
			f.git("push", "-u", "origin", "main")
			if tc.setup != nil {
				tc.setup(f)
			}
			preview := tc.preview(f)
			i := slices.IndexFunc(preview.Warnings, func(issue Issue) bool { return issue.Code == "pushed" })
			if i < 0 {
				t.Fatalf("warnings %+v", preview.Warnings)
			}
			message := preview.Warnings[i].Message
			for _, claim := range []string{behind, diverged} {
				if strings.Contains(message, claim) != (claim == tc.want) {
					t.Fatalf("want %q in %q", tc.want, message)
				}
			}
			if !strings.Contains(message, "还原提交 (Revert)") {
				t.Fatalf("no way forward: %q", message)
			}
		})
	}
}

func TestUndoCommitNeverOverwritesAnotherDraftSilently(t *testing.T) {
	t.Parallel()
	tests := []struct {
		action                   string
		subject, body, wantState string
	}{
		{DraftActionKeep, "mine", "my body", DraftOutcomeKept},
		{DraftActionReplace, "feat: second", "Why it changed.\nMore detail.", DraftOutcomeReplaced},
		{DraftActionMerge, "mine", "my body\n\n" + undoneMessage, DraftOutcomeMerged},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			save := func(subject string, revision int) {
				t.Helper()
				if _, err := f.s.PutCommitDraft(context.Background(), f.repo, f.tree, PutCommitDraftRequest{Subject: subject, Body: "my body", BaseRevision: revision}); err != nil {
					t.Fatal(err)
				}
			}
			save("mine", 0)
			preview := f.previewUndo()
			if preview.Draft.State != UndoDraftConflict || preview.Draft.CurrentSubject != "mine" {
				t.Fatalf("draft %+v", preview.Draft)
			}
			if _, err := f.undo(context.Background(), preview, nil); !errors.Is(err, ErrBlocked) || f.head() != f.second {
				t.Fatalf("undo without a draft choice: %v", err)
			}

			choose := func(req *ExecuteUndoCommitRequest) { req.DraftAction = tt.action }
			preview = f.previewUndo()
			save("mine, edited elsewhere", 1)
			if _, err := f.undo(context.Background(), preview, choose); !errors.Is(err, ErrStale) || f.head() != f.second {
				t.Fatalf("undo after another draft edit: %v", err)
			}
			save("mine", 2)

			res, err := f.undo(context.Background(), f.previewUndo(), choose)
			if err != nil || res.DraftOutcome != tt.wantState || res.CommitMessage != undoneMessage {
				t.Fatalf("result %+v %v", res, err)
			}
			if draft := f.draft(); draft.Subject != tt.subject || draft.Body != tt.body {
				t.Fatalf("draft %q %q", draft.Subject, draft.Body)
			}
		})
	}
}

func TestResetModesChangeOnlyWhatTheyAnnounceAndCanBeRecovered(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{ResetSoft, ResetMixed, ResetHard} {
		for _, dirty := range []bool{false, true} {
			name := mode + " clean"
			if dirty {
				name = mode + " dirty"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newResetFixture(t)
				if dirty {
					f.dirty()
				}
				before := f.content()
				preview := f.previewReset(f.first, mode)
				if wantSnapshot := dirty && mode != ResetSoft; preview.SnapshotPlanned != wantSnapshot {
					t.Fatalf("snapshot planned %v", preview.SnapshotPlanned)
				}
				if dirty && (preview.StagedCount != 2 || preview.UnstagedCount != 2 || preview.UntrackedCount != 1) {
					t.Fatalf("counts %+v", preview)
				}
				if dirty && mode == ResetHard && !slices.Equal(preview.DiscardedPaths, []string{"a.txt", "keep.txt", "staged.txt"}) {
					t.Fatalf("discarded %q", preview.DiscardedPaths)
				}
				res, err := f.reset(context.Background(), preview)
				if err != nil || res.Outcome != ResetOutcomeCompleted {
					t.Fatalf("reset %+v %v", res, err)
				}

				want := maps.Clone(before)
				want["HEAD"] = f.first
				targetIndex := gitTest(t, f.dir, "ls-tree", "-r", "--format=%(objectmode) %(objectname) 0%x09%(path)", f.first)
				switch mode {
				case ResetMixed:
					want["index"] = targetIndex
				case ResetHard:
					want["index"] = targetIndex
					want["file a.txt"], want["file keep.txt"] = "1\n", "keep\n"
					delete(want, "file b.txt")
					delete(want, "file staged.txt")
				}
				f.sameContent(want, "after reset")
				if (res.SnapshotRef != "") != preview.SnapshotPlanned {
					t.Fatalf("snapshot ref %q, planned %v", res.SnapshotRef, preview.SnapshotPlanned)
				}
				if res.SnapshotRef != "" && f.git("rev-parse", res.SnapshotRef) != res.SnapshotOID {
					t.Fatalf("snapshot ref %s does not hold %s", res.SnapshotRef, res.SnapshotOID)
				}
				f.recover(res.RecoveryCommand)
				f.sameContent(before, "recovery command")
				if stash := f.git("stash", "list"); stash != "" {
					t.Fatalf("the snapshot leaked into the stash list: %s", stash)
				}
			})
		}
	}
}

func TestResetHardOnCurrentCommitDiscardsAndRecovers(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	if codes := issueCodes(f.previewReset(f.second, ResetHard).Blockers); !slices.Equal(codes, []string{"no_effect"}) {
		t.Fatalf("clean reset to HEAD: %v", codes)
	}
	f.dirty()
	before := f.content()
	res, err := f.reset(context.Background(), f.previewReset(f.second, ResetHard))
	if err != nil {
		t.Fatal(err)
	}
	if status := f.git("status", "--porcelain"); status != "?? untracked.txt" || f.head() != f.second {
		t.Fatalf("status %q", status)
	}
	f.recover(res.RecoveryCommand)
	f.sameContent(before, "recovery command")
}

// Git finds nothing to stash when only a submodule pointer is staged; the
// pointer must still survive.
func TestResetHardKeepsStagedSubmodulePointer(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	if err := os.Mkdir(filepath.Join(f.dir, "module"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.git("update-index", "--add", "--cacheinfo", "160000,"+f.first+",module")
	index := f.git("ls-files", "-s")
	res, err := f.reset(context.Background(), f.previewReset(f.first, ResetHard))
	if err != nil {
		t.Fatal(err)
	}
	f.recover(res.RecoveryCommand)
	if got := f.git("ls-files", "-s"); got != index || f.head() != f.second {
		t.Fatalf("index after recovery:\n%s\nwant\n%s", got, index)
	}
}

func TestResetToUnrelatedCommitAnnouncesJoiningCommits(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	f.git("checkout", "-b", "side", f.first)
	f.git("commit", "--allow-empty", "-m", "side")
	side := f.head()
	f.git("checkout", "main")
	preview := f.previewReset(side, ResetSoft)
	if preview.Leaving.Total != 1 || preview.Joining.Total != 1 || preview.Joining.Items[0].Hash != side || !slices.Contains(issueCodes(preview.Warnings), "joining") {
		t.Fatalf("preview %+v", preview)
	}
}

// Every case holds content that git reset --hard would delete or that no
// snapshot can hold.
func TestResetHardBlocksWhatNoSnapshotCouldSave(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(f *resetFixture)
		want  string
	}{
		{"untracked file in the way", func(f *resetFixture) {
			f.git("rm", "--cached", "keep.txt")
			f.git("commit", "-m", "untrack")
			f.write("keep.txt", "precious\n")
		}, "untracked_overwrite"},
		{"ignored file in the way", func(f *resetFixture) {
			f.git("rm", "--cached", "keep.txt")
			f.write(".gitignore", "keep.txt\n")
			f.git("add", ".gitignore")
			f.git("commit", "-m", "ignore")
			f.write("keep.txt", "precious\n")
		}, "untracked_overwrite"},
		{"untracked directory in the way", func(f *resetFixture) {
			f.git("rm", "keep.txt")
			f.git("commit", "-m", "remove")
			f.write("keep.txt/precious", "precious\n")
		}, "untracked_overwrite"},
		{"untracked file replaces a parent directory", func(f *resetFixture) {
			f.write("nested/file", "x\n")
			f.git("add", ".")
			f.git("commit", "-m", "nested")
			f.first = f.head()
			f.git("rm", "-r", "nested")
			f.git("commit", "-m", "remove")
			f.write("nested", "precious\n")
		}, "untracked_overwrite"},
		{"untracked directory replaces a deleted tracked file", func(f *resetFixture) {
			if err := os.Remove(filepath.Join(f.dir, "keep.txt")); err != nil {
				f.t.Fatal(err)
			}
			f.write("keep.txt/precious", "precious\n")
		}, "untracked_overwrite"},
		{"intent to add", func(f *resetFixture) {
			f.write("new.txt", "precious\n")
			f.git("add", "-N", "new.txt")
		}, "intent_to_add"},
		{"assume-unchanged edit", func(f *resetFixture) {
			f.git("update-index", "--assume-unchanged", "keep.txt")
			f.write("keep.txt", "precious\n")
		}, "hidden_changes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			tt.setup(f)
			if codes := issueCodes(f.previewReset(f.first, ResetHard).Blockers); !slices.Equal(codes, []string{tt.want}) {
				t.Fatalf("blockers %v, want %s", codes, tt.want)
			}
		})
	}
}

func TestResetRejectsChangesAfterPreview(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mode   string
		change func(f *resetFixture)
	}{
		{"commit", ResetSoft, func(f *resetFixture) { f.git("commit", "--allow-empty", "-m", "external") }},
		{"branch switch", ResetSoft, func(f *resetFixture) { f.git("checkout", "-b", "other") }},
		{"staging", ResetMixed, func(f *resetFixture) { f.write("late.txt", "late\n"); f.git("add", "late.txt") }},
		{"file edit", ResetHard, func(f *resetFixture) { f.write("keep.txt", "late\n") }},
		{"push state", ResetSoft, func(f *resetFixture) { f.git("update-ref", "refs/remotes/origin/main", "HEAD") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newResetFixture(t)
			f.git("remote", "add", "origin", "/nonexistent")
			preview := f.previewReset(f.first, tt.mode)
			tt.change(f)
			before := f.content()
			if _, err := f.reset(context.Background(), preview); !errors.Is(err, ErrStale) {
				t.Fatalf("err = %v, want stale", err)
			}
			f.sameContent(before, "rejected reset")
			if refs := f.git("for-each-ref", "refs/webmux/"); refs != "" {
				t.Fatalf("rejected reset left refs %s", refs)
			}
		})
	}

	t.Run("hard without acknowledgement", func(t *testing.T) {
		t.Parallel()
		f := newResetFixture(t)
		preview := f.previewReset(f.first, ResetHard)
		_, err := f.s.ExecuteReset(context.Background(), ExecuteResetRequest{RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: preview.ConfirmationID})
		if !errors.Is(err, ErrBlocked) || f.head() != f.second {
			t.Fatalf("err = %v, head %s", err, f.head())
		}
	})
}

func TestResetNeedsSessionAcknowledgement(t *testing.T) {
	t.Parallel()
	f := newResetFixture(t)
	item, err := f.s.CreateSession(context.Background(), sessioncreate.Input{Cwd: f.dir, Cmd: []string{"/bin/sh", "-c", "printf READY; read value"}})
	if err != nil {
		t.Fatal(err)
	}
	waitOutput(t, item, "READY")
	preview := f.previewUndo()
	if len(preview.Sessions) != 1 || !slices.Contains(issueCodes(preview.Warnings), issueSessions) {
		t.Fatalf("sessions %+v warnings %+v", preview.Sessions, preview.Warnings)
	}
	if _, err := f.undo(context.Background(), preview, nil); !errors.Is(err, ErrBlocked) || f.head() != f.second {
		t.Fatalf("unacknowledged sessions: %v", err)
	}
	if _, err := f.undo(context.Background(), f.previewUndo(), func(req *ExecuteUndoCommitRequest) { req.AcknowledgeSessions = true }); err != nil {
		t.Fatal(err)
	}
	if item.Info().Status == session.StatusExited {
		t.Fatal("undo stopped the session")
	}
}
