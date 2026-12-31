package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// planFixture has five commits after base on main:
//
//	0 adds a.txt, 1 adds b.txt, 2 is empty, 3 changes b.txt, 4 adds e.txt
type planFixture struct {
	*resetFixture
	base    string
	commits []string
}

func newPlanFixture(t *testing.T) *planFixture {
	t.Helper()
	isolateGit(t)
	f := &planFixture{resetFixture: &resetFixture{t: t, dir: initRepo(t), state: t.TempDir()}}
	f.git("config", "user.name", "Committer")
	f.git("config", "user.email", "committer@example.com")
	f.base = f.head()
	f.commit("add a", map[string]string{"a.txt": "a\n"})
	f.commit("add b\n\nWith a body.", map[string]string{"b.txt": "one\n"})
	f.commit("nothing yet", nil)
	f.commit("change b", map[string]string{"b.txt": "two\n"})
	f.commit("add e", map[string]string{"e.txt": "e\n"})
	f.s, _ = testService(t, f.state, f.dir)
	repo := registerTest(t, f.s, f.dir)
	f.repo, f.tree = repo.ID, repo.Worktrees[0].ID
	return f
}

// commit gives every commit its own author and date.
func (f *planFixture) commit(message string, files map[string]string) {
	f.t.Helper()
	for name, content := range files {
		f.write(name, content)
	}
	n := len(f.commits)
	f.git("add", ".")
	gitTestEnv(f.t, f.dir, []string{
		fmt.Sprintf("GIT_AUTHOR_NAME=Author %d", n), fmt.Sprintf("GIT_AUTHOR_EMAIL=author%d@example.com", n),
		fmt.Sprintf("GIT_AUTHOR_DATE=%d +0300", 1600000000+n),
	}, "commit", "--allow-empty", "-m", message)
	f.commits = append(f.commits, f.head())
}

func (f *planFixture) preview() RebasePlanPreview {
	f.t.Helper()
	preview, err := f.s.PreviewRebasePlan(context.Background(), RebasePlanPreviewRequest{RepositoryID: f.repo, WorktreeID: f.tree, BaseOID: f.base})
	if err != nil {
		f.t.Fatal(err)
	}
	return preview
}

func (f *planFixture) step(commit int, action string, message ...string) RebasePlanStep {
	return RebasePlanStep{OID: f.commits[commit], Action: action, Message: strings.Join(message, "")}
}

// picks keeps every commit from first on.
func (f *planFixture) picks(first int) []RebasePlanStep {
	var steps []RebasePlanStep
	for i := first; i < len(f.commits); i++ {
		steps = append(steps, f.step(i, RebasePick))
	}
	return steps
}

func (f *planFixture) execute(ctx context.Context, preview RebasePlanPreview, steps ...RebasePlanStep) (DivergenceResult, error) {
	f.t.Helper()
	if len(preview.Blockers) > 0 {
		f.t.Fatalf("plan blocked: %+v", preview.Blockers)
	}
	return f.s.ExecuteRebasePlan(ctx, ExecuteRebasePlanRequest{
		RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: preview.ConfirmationID, ClientRequestID: "plan-1", Steps: steps,
	})
}

func (f *planFixture) mustExecute(outcome string, steps ...RebasePlanStep) DivergenceResult {
	f.t.Helper()
	res, err := f.execute(context.Background(), f.preview(), steps...)
	if err != nil || res.Outcome != outcome {
		f.t.Fatalf("outcome %q, want %q: %s %v", res.Outcome, outcome, res.Summary, err)
	}
	return res
}

func (f *planFixture) resume() (DivergenceResult, error) {
	f.t.Helper()
	return f.s.ContinueOperation(context.Background(), ContinueOperationRequest{RepositoryID: f.repo, WorktreeID: f.tree, Kind: "rebase"})
}

func (f *planFixture) mustResume(outcome string) DivergenceResult {
	f.t.Helper()
	res, err := f.resume()
	if err != nil || res.Outcome != outcome {
		f.t.Fatalf("continue ended %q, want %q: %s %v", res.Outcome, outcome, res.Summary, err)
	}
	return res
}

func (f *planFixture) abort() (DivergenceResult, error) {
	f.t.Helper()
	preview, err := f.s.PreviewAbortOperation(context.Background(), f.repo, f.tree)
	if err != nil {
		return DivergenceResult{}, err
	}
	return f.s.AbortOperation(context.Background(), ExecuteAbortOperationRequest{RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: preview.ConfirmationID})
}

func (f *planFixture) inProgress() InProgressOperation {
	f.t.Helper()
	op, err := f.s.InspectInProgressOperation(context.Background(), f.repo, f.tree)
	if err != nil {
		f.t.Fatal(err)
	}
	return op
}

// planOperation is the ledger entry of the plan itself.
func (f *planFixture) planOperation() GitOperation {
	f.t.Helper()
	list, err := f.s.ListGitOperations(f.repo, f.tree, 50)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, op := range list {
		if op.Kind == GitOpRebasePlan {
			return op
		}
	}
	f.t.Fatal("plan not recorded")
	return GitOperation{}
}

func (f *planFixture) restart() {
	f.t.Helper()
	f.s.Close()
	f.s, _ = testService(f.t, f.state, f.dir)
}

// hook installs an executable Git hook.
func (f *planFixture) hook(name, script string) {
	f.t.Helper()
	path := filepath.Join(f.dir, ".git", "hooks", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // Git only runs executable hooks.
		f.t.Fatal(err)
	}
}

// history returns message, author and author date of the commits after base.
func (f *planFixture) history() []string {
	f.t.Helper()
	out := f.git("log", "--reverse", "--date=raw", "--format=%B%x00%an %ad%x01", f.base+"..")
	var entries []string
	for _, entry := range strings.Split(out, "\x01") {
		if message, author, ok := strings.Cut(strings.TrimLeft(entry, "\n"), "\x00"); ok {
			entries = append(entries, strings.TrimRight(message, "\n")+" | "+author)
		}
	}
	return entries
}

func byAuthor(message string, author int) string {
	return fmt.Sprintf("%s | Author %d %d +0300", message, author, 1600000000+author)
}

func (f *planFixture) wantHistory(want ...string) {
	f.t.Helper()
	if got := f.history(); !slices.Equal(got, want) {
		f.t.Fatalf("history:\n got %q\nwant %q", got, want)
	}
}

const awkwardMessage = "amend! $(touch pwned) `touch pwned`\n\n# not a comment\n; touch pwned\n--- 'quoted\" \\ \n中文说明"

func TestRebasePlanGivesExactlyThePlannedHistory(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	// Settings that would each change what git rebase does with the plan.
	for _, setting := range []string{
		"rebase.autoSquash=true", "rebase.updateRefs=true", "rebase.autoStash=true", "rebase.rebaseMerges=true",
		"rebase.missingCommitsCheck=error", "rebase.abbreviateCommands=true", "commit.cleanup=strip", "commit.verbose=true",
		"core.commentChar=p", "sequence.editor=false", "core.editor=false",
	} {
		key, value, _ := strings.Cut(setting, "=")
		f.git("config", key, value)
	}
	f.git("branch", "stacked", f.commits[3])
	old := f.head()

	preview := f.preview()
	if len(preview.Commits) != 5 || preview.Commits[0].Hash != f.commits[0] || !preview.Commits[2].Empty || preview.Commits[1].Empty ||
		preview.Commits[1].Message != "add b\n\nWith a body." || preview.Commits[1].AuthorName != "Author 1" {
		t.Fatalf("commits: %+v", preview.Commits)
	}
	if !hasBlocker(preview.Warnings, "other_branches") {
		t.Fatalf("stacked branch not reported: %+v", preview.Warnings)
	}
	steps := []RebasePlanStep{
		f.step(4, RebaseReword, "\r\n"+strings.ReplaceAll(awkwardMessage, "\n", "\r\n")+"\n\n"),
		f.step(1, RebasePick), f.step(3, RebaseFixup),
		f.step(2, RebasePick, "melted"), f.step(0, RebaseSquash),
	}
	res, err := f.execute(context.Background(), preview, steps...)
	if err != nil || res.Outcome != DivergenceOutcomeCompleted || len(res.ReviewReasons) > 0 {
		t.Fatalf("result %+v %v", res, err)
	}
	f.wantHistory(byAuthor(awkwardMessage, 4), byAuthor("add b\n\nWith a body.", 1), byAuthor("melted", 2))
	if f.git("rev-parse", "HEAD^{tree}") != f.git("rev-parse", old+"^{tree}") || !strings.Contains(res.Summary, "一致") {
		t.Fatalf("content changed: %s", res.Summary)
	}
	if status := f.git("status", "--porcelain"); status != "" {
		t.Fatalf("worktree not clean: %q", status)
	}
	if f.git("rev-parse", "stacked") != f.commits[3] || f.git("symbolic-ref", "HEAD") != "refs/heads/main" {
		t.Fatal("moved another branch")
	}
	if got := f.git("log", "-1", "--format=%cn"); got == "Author 2" {
		t.Fatalf("committer = %q", got)
	}

	after := f.head()
	again, err := f.execute(context.Background(), preview, steps...)
	if err != nil || again.OperationID != res.OperationID || again.RecoveryCommand != res.RecoveryCommand || f.head() != after {
		t.Fatalf("repeated request: %+v %v", again, err)
	}
	if f.git("rev-parse", res.RecoveryRef) != old {
		t.Fatal("recovery ref does not hold the old HEAD")
	}
	f.recover(res.RecoveryCommand)
	if f.head() != old {
		t.Fatal("recovery command did not restore HEAD")
	}
}

func TestRebasePlanDropAndUnchangedPrefix(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	res := f.mustExecute(DivergenceOutcomeCompleted, f.step(0, RebasePick), f.step(1, RebasePick), f.step(2, RebasePick), f.step(3, RebaseDrop), f.step(4, RebasePick))
	f.wantHistory(byAuthor("add a", 0), byAuthor("add b\n\nWith a body.", 1), byAuthor("nothing yet", 2), byAuthor("add e", 4))
	if f.git("rev-parse", "HEAD~1") != f.commits[2] || !strings.Contains(res.Summary, "不同") || f.git("show", "HEAD:b.txt") != "one" {
		t.Fatalf("result %+v", res)
	}
}

func TestRebasePlanKeepsForeignEncoding(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	f.write("latin.txt", "x\n")
	f.git("add", ".")
	message := filepath.Join(t.TempDir(), "message")
	putFile(t, message, "caf\xe9 # crème?\n") // "crème" is valid UTF-8 inside a Latin-1 message
	f.git("-c", "i18n.commitEncoding=ISO-8859-1", "commit", "-F", message)
	f.commits = append(f.commits, f.head())
	want := f.git("log", "-1", "--encoding=UTF-8", "--format=%B")

	res := f.mustExecute(DivergenceOutcomeCompleted, f.step(5, RebasePick), f.step(0, RebaseFixup), f.step(1, RebasePick), f.step(2, RebasePick), f.step(3, RebasePick), f.step(4, RebasePick))
	if got := f.git("log", "-1", "--encoding=UTF-8", "--format=%B", "HEAD~4"); got != want || len(res.ReviewReasons) > 0 {
		t.Fatalf("message %q, want %q: %v", got, want, res.ReviewReasons)
	}
}

func TestRebasePlanRejectsInvalidPlans(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	before := f.content()
	unknown := RebasePlanStep{OID: f.base, Action: RebasePick}
	dropAll := []RebasePlanStep{}
	for i := range f.commits {
		dropAll = append(dropAll, f.step(i, RebaseDrop))
	}
	replaceFirst := func(steps ...RebasePlanStep) []RebasePlanStep { return append(steps, f.picks(len(steps))...) }
	tests := map[string][]RebasePlanStep{
		"no steps":                     nil,
		"missing commit":               f.picks(1),
		"repeated commit":              append(f.picks(1), f.step(1, RebasePick)),
		"foreign commit":               replaceFirst(unknown),
		"extra commit":                 append(f.picks(0), unknown),
		"unknown action":               replaceFirst(f.step(0, "exec")),
		"squash first":                 replaceFirst(f.step(0, RebaseSquash)),
		"fixup after only drops":       replaceFirst(f.step(0, RebaseDrop), f.step(1, RebaseFixup)),
		"everything dropped":           dropAll,
		"nothing changed":              f.picks(0),
		"reword without message":       replaceFirst(f.step(0, RebaseReword)),
		"reword to blank":              replaceFirst(f.step(0, RebaseReword, " \n\t\n")),
		"squash without message":       replaceFirst(f.step(0, RebasePick), f.step(1, RebaseSquash)),
		"message on the squash":        replaceFirst(f.step(0, RebasePick, "both"), f.step(1, RebaseSquash, "both")),
		"message on an unused pick":    replaceFirst(f.step(0, RebasePick, "ignored?"), f.step(1, RebaseFixup)),
		"message with NUL":             replaceFirst(f.step(0, RebaseReword, "a\x00b")),
		"message that is not UTF-8":    replaceFirst(f.step(0, RebaseReword, "a\xffb")),
		"message beyond the limit":     replaceFirst(f.step(0, RebaseReword, strings.Repeat("a", maxRebasePlanMessageBytes+1))),
		"commit named by an option":    replaceFirst(RebasePlanStep{OID: "--exec=touch pwned", Action: RebasePick}),
		"commit named by abbreviation": replaceFirst(RebasePlanStep{OID: f.commits[0][:12], Action: RebaseDrop}),
	}
	for name, steps := range tests {
		if _, err := f.execute(context.Background(), f.preview(), steps...); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	f.sameContent(before, "rejected plans must change nothing")
	if refs := f.git("for-each-ref", "refs/webmux"); refs != "" {
		t.Fatalf("rejected plans left refs: %s", refs)
	}
}

func TestRebasePlanBlockers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(f *planFixture)
		want  string
	}{
		{name: "staged change", want: "dirty_worktree", setup: func(f *planFixture) { f.write("a.txt", "x\n"); f.git("add", ".") }},
		{name: "unstaged change", want: "dirty_worktree", setup: func(f *planFixture) { f.write("a.txt", "x\n") }},
		{name: "merge in range", want: "merge_commits", setup: func(f *planFixture) {
			f.git("switch", "-c", "side", f.base)
			f.write("side.txt", "s\n")
			f.git("add", ".")
			f.git("commit", "-m", "side")
			f.git("switch", "main")
			f.git("merge", "--no-edit", "side")
		}},
		{name: "base on another branch", want: "base_not_ancestor", setup: func(f *planFixture) {
			f.git("switch", "-c", "side", f.base)
			f.git("commit", "--allow-empty", "-m", "side")
			f.base = f.head()
			f.git("switch", "main")
		}},
		{name: "nothing after base", want: "empty_range", setup: func(f *planFixture) { f.base = f.head() }},
		{name: "detached", want: "detached_head", setup: func(f *planFixture) { f.git("switch", "--detach") }},
		{name: "unfinished operation", want: "operation_in_progress", setup: func(f *planFixture) { f.git("bisect", "start") }},
		{name: "checked out twice", want: "branch_checked_out", setup: func(f *planFixture) {
			f.git("worktree", "add", "--force", filepath.Join(filepath.Dir(f.dir), "twin"), "main")
		}},
		{name: "ignored file where the range had one", want: "untracked_overwrite", setup: func(f *planFixture) {
			f.write("secret.env", "tracked once\n")
			f.git("add", ".")
			f.git("commit", "-m", "leak")
			f.git("rm", "-q", "--cached", "secret.env")
			f.write(".gitignore", "*.env\n")
			f.git("add", ".gitignore")
			f.git("commit", "-m", "unleak")
			f.write("secret.env", "mine\n")
		}},
		{name: "hidden edit", want: "hidden_changes", setup: func(f *planFixture) {
			f.git("update-index", "--assume-unchanged", "tracked")
			f.write("tracked", "mine\n")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlanFixture(t)
			tt.setup(f)
			before := map[string]string{"HEAD": f.head(), "status": f.git("status", "--porcelain")}
			preview := f.preview()
			if preview.ConfirmationID != "" || !hasBlocker(preview.Blockers, tt.want) {
				t.Fatalf("blockers %+v, want %s", preview.Blockers, tt.want)
			}
			if f.head() != before["HEAD"] || f.git("status", "--porcelain") != before["status"] {
				t.Fatal("preview changed the repository")
			}
		})
	}
}

// Only a plan that rewrites a pushed commit has to be acknowledged.
func TestRebasePlanPushedCommits(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	f.git("init", "--bare", remote)
	f.git("remote", "add", "origin", remote)
	f.git("push", "origin", f.commits[1]+":refs/heads/main")
	f.git("fetch", "origin")

	preview := f.preview()
	if !preview.Commits[1].Pushed || preview.Commits[2].Pushed || !hasBlocker(preview.Warnings, "pushed") {
		t.Fatalf("pushed commits: %+v %+v", preview.Commits, preview.Warnings)
	}
	before := f.head()
	reworded := append([]RebasePlanStep{f.step(0, RebasePick), f.step(1, RebaseReword, "new")}, f.picks(2)...)
	if _, err := f.execute(context.Background(), preview, reworded...); !isSubkind(err, ErrBlocked) || f.head() != before {
		t.Fatalf("rewrote pushed commits without acknowledgement: %v", err)
	}
	f.mustExecute(DivergenceOutcomeCompleted, append(f.picks(0)[:4], f.step(4, RebaseReword, "local only"))...)

	res, err := f.s.ExecuteRebasePlan(context.Background(), ExecuteRebasePlanRequest{
		RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: func() string {
			f.commits[4] = f.head()
			return f.preview().ConfirmationID
		}(), Steps: append([]RebasePlanStep{f.step(0, RebasePick), f.step(1, RebaseReword, "new")}, f.picks(2)...), AcknowledgePushed: true,
	})
	if err != nil || res.Outcome != DivergenceOutcomeCompleted {
		t.Fatalf("acknowledged plan: %+v %v", res, err)
	}
	if f.git("rev-parse", "origin/main") != f.commits[1] {
		t.Fatal("moved the remote-tracking branch")
	}
}

// What the preview says about the upstream has to match the branch a plan
// leaves: rewriting makes it diverge, dropping the newest commits does not.
func TestRebasePlanTellsWhatTheUpstreamHolds(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *planFixture {
		f := newPlanFixture(t)
		remote := filepath.Join(t.TempDir(), "remote.git")
		f.git("init", "--bare", remote)
		f.git("remote", "add", "origin", remote)
		f.git("push", "-u", "origin", "main")
		return f
	}
	upstream := func(f *planFixture) RebasePlanUpstream {
		preview := f.preview()
		if i := slices.IndexFunc(preview.Warnings, func(issue Issue) bool { return issue.Code == "pushed" }); i < 0 || strings.Contains(preview.Warnings[i].Message, "分叉") {
			f.t.Fatalf("the outcome depends on the plan: %+v", preview.Warnings)
		}
		if preview.Upstream == nil {
			return RebasePlanUpstream{}
		}
		return *preview.Upstream
	}
	for _, tc := range []struct {
		name          string
		setup         func(*planFixture)
		want          RebasePlanUpstream
		steps         func(*planFixture) []RebasePlanStep
		ahead, behind string
	}{
		{"dropping the newest", nil, RebasePlanUpstream{"origin/main", 5}, func(f *planFixture) []RebasePlanStep {
			return append(f.picks(0)[:3], f.step(3, RebaseDrop), f.step(4, RebaseDrop))
		}, "0", "2"},
		{"dropping an earlier one", nil, RebasePlanUpstream{"origin/main", 5}, func(f *planFixture) []RebasePlanStep {
			return append(f.picks(0)[:2], f.step(2, RebaseDrop), f.step(3, RebasePick), f.step(4, RebasePick))
		}, "2", "3"},
		{"dropping local and pushed ones", func(f *planFixture) {
			f.git("push", "--force", "origin", f.commits[2]+":main")
		}, RebasePlanUpstream{"origin/main", 3}, func(f *planFixture) []RebasePlanStep {
			return append(f.picks(0)[:2], f.step(2, RebaseDrop), f.step(3, RebaseDrop), f.step(4, RebaseDrop))
		}, "0", "1"},
		{"pushed only elsewhere", func(f *planFixture) {
			f.git("push", "origin", "main:kept")
			f.git("push", "--force", "origin", f.base+":main")
		}, RebasePlanUpstream{}, nil, "", ""},
		{"no upstream", func(f *planFixture) { f.git("branch", "--unset-upstream") }, RebasePlanUpstream{}, nil, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := setup(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			if got := upstream(f); got != tc.want {
				t.Fatalf("upstream %+v, want %+v", got, tc.want)
			}
			if tc.steps == nil {
				return
			}
			if _, err := f.s.ExecuteRebasePlan(context.Background(), ExecuteRebasePlanRequest{
				RepositoryID: f.repo, WorktreeID: f.tree, ConfirmationID: f.preview().ConfirmationID, Steps: tc.steps(f), AcknowledgePushed: true,
			}); err != nil {
				t.Fatal(err)
			}
			if got := f.git("rev-list", "--left-right", "--count", "HEAD...origin/main"); got != tc.ahead+"\t"+tc.behind {
				t.Fatalf("ahead and behind %q, want %s and %s", got, tc.ahead, tc.behind)
			}
		})
	}
}

func TestRebasePlanRefusesStalePreview(t *testing.T) {
	t.Parallel()
	f := newPlanFixture(t)
	preview := f.preview()
	steps := append([]RebasePlanStep{f.step(1, RebasePick), f.step(0, RebasePick)}, f.picks(2)...)
	f.git("commit", "--allow-empty", "-m", "newer")
	newer := f.head()
	if _, err := f.execute(context.Background(), preview, steps...); !isSubkind(err, ErrStale) || f.head() != newer {
		t.Fatalf("err = %v", err)
	}
}

func TestGitVersionAtLeast(t *testing.T) {
	t.Parallel()
	for output, want := range map[string]bool{
		"git version 2.36.0\n": true, "git version 2.35.9": false, "git version 3.0": true, "git version 1.99.1": false,
		"git version 2.39.5 (Apple Git-154)": true, "git version 2.47.1.windows.2": true, "git version next": true, "": true,
	} {
		if got := gitVersionAtLeast(output, 2, 36); got != want {
			t.Errorf("%q: %v", output, got)
		}
	}
}
