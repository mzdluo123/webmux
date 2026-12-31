package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// divergedFixture publishes branch with one commit and then rewrites it
// locally: old is at the remote, tip is local.
type divergedFixture struct {
	t            *testing.T
	s            *Service
	repo         Repository
	root, remote string
	state        string
	branch       string
	old, tip     string
}

func newDivergedFixture(t *testing.T, branch string) *divergedFixture {
	t.Helper()
	isolateGit(t)
	f := &divergedFixture{t: t, state: t.TempDir(), branch: branch}
	f.s, f.repo, f.root, f.remote = upstreamFixtureState(t, f.state)
	gitTest(t, f.root, "checkout", "-q", "-b", branch)
	f.old = localCommit(t, f.root, "published")
	gitTest(t, f.root, "push", "-q", "-u", "origin", "refs/heads/"+branch)
	gitTest(t, f.root, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
	f.tip = gitTest(t, f.root, "rev-parse", "HEAD")
	return f
}

func (f *divergedFixture) remoteOID(branch string) string {
	f.t.Helper()
	return gitTest(f.t, f.remote, "for-each-ref", "--format=%(objectname)", "refs/heads/"+branch)
}

// overtake lets somebody else push a new commit onto the published one.
func (f *divergedFixture) overtake() string {
	f.t.Helper()
	oid := gitTest(f.t, f.remote, "-c", "user.name=other", "-c", "user.email=other@example.invalid", "commit-tree", "-p", f.old, "-m", "from another device", f.old+"^{tree}")
	gitTest(f.t, f.remote, "update-ref", "refs/heads/"+f.branch, oid, f.old)
	return oid
}

func (f *divergedFixture) previewForce() ForcePushPreview {
	f.t.Helper()
	preview, err := f.s.PreviewForcePush(context.Background(), f.repo.ID, f.branch)
	if err != nil {
		f.t.Fatal(err)
	}
	return preview
}

func (f *divergedFixture) previewDelete() RemoteBranchDeletePreview {
	f.t.Helper()
	preview, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, "refs/remotes/origin/"+f.branch)
	if err != nil {
		f.t.Fatal(err)
	}
	return preview
}

func (f *divergedFixture) force(ctx context.Context, preview ForcePushPreview, id string) (RemoteUpdateResult, error) {
	f.t.Helper()
	if preview.ConfirmationID == "" {
		f.t.Fatalf("blocked: %+v", preview.Blockers)
	}
	return f.s.ForcePush(ctx, ForcePushRequest{RepositoryID: f.repo.ID, ConfirmationID: preview.ConfirmationID, ClientRequestID: id, AcknowledgeReplaced: true, AcknowledgeUnknown: true})
}

func (f *divergedFixture) remove(ctx context.Context, preview RemoteBranchDeletePreview, id string) (RemoteUpdateResult, error) {
	f.t.Helper()
	if preview.ConfirmationID == "" {
		f.t.Fatalf("blocked: %+v", preview.Blockers)
	}
	return f.s.DeleteRemoteBranch(ctx, RemoteBranchDeleteRequest{RepositoryID: f.repo.ID, ConfirmationID: preview.ConfirmationID, ClientRequestID: id, AcknowledgeDelete: true, AcknowledgeUnmerged: true})
}

// eachUpdate runs one scenario for a force push and for a deletion. run
// previews; what it returns executes.
func eachUpdate(t *testing.T, scenario func(t *testing.T, f *divergedFixture, wanted string, run func() func(id string) RemoteUpdateResult)) {
	t.Helper()
	for _, kind := range []string{GitOpForcePush, GitOpRemoteBranchDelete} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := newDivergedFixture(t, "feat/x")
			wanted := f.tip
			if kind == GitOpRemoteBranchDelete {
				wanted = ""
			}
			scenario(t, f, wanted, func() func(id string) RemoteUpdateResult {
				var execute func(id string) (RemoteUpdateResult, error)
				if kind == GitOpForcePush {
					preview := f.previewForce()
					execute = func(id string) (RemoteUpdateResult, error) { return f.force(context.Background(), preview, id) }
				} else {
					preview := f.previewDelete()
					execute = func(id string) (RemoteUpdateResult, error) { return f.remove(context.Background(), preview, id) }
				}
				return func(id string) RemoteUpdateResult {
					t.Helper()
					result, err := execute(id)
					if err != nil {
						t.Fatal(err)
					}
					return result
				}
			})
		})
	}
}

func TestForcePushReplacesExactlyThePreviewedCommit(t *testing.T) {
	t.Parallel()
	f := newDivergedFixture(t, "feat/x")
	gitTest(t, f.root, "tag", "released", f.old)
	preview := f.previewForce()
	if preview.ExpectedOID != f.old || preview.Commit != f.tip || preview.PushURL != f.remote || preview.Target != "feat/x" || preview.Protection != "" ||
		preview.Replaced == nil || preview.Replaced.Total != 1 || preview.Replaced.Items[0].Subject != "published" ||
		preview.Pushing.Total != 1 || preview.Pushing.Items[0].Subject != "rewritten" || !slices.Equal(preview.Tags, []string{"released"}) ||
		!slices.Equal(issueCodes(preview.Warnings), []string{"default_unknown"}) {
		t.Fatalf("preview %+v", preview)
	}
	// The ordinary push of the same branch stays blocked.
	if ordinary := previewPush(t, f.s, f.repo, "feat/x", "", ""); !slices.Contains(issueCodes(ordinary.Blockers), issueDiverged) {
		t.Fatalf("ordinary push %+v", ordinary)
	}
	if _, err := f.s.ForcePush(context.Background(), ForcePushRequest{RepositoryID: f.repo.ID, ConfirmationID: preview.ConfirmationID}); !isSubkind(err, ErrBlocked) || f.remoteOID("feat/x") != f.old {
		t.Fatalf("unacknowledged: %v", err)
	}

	preview = f.previewForce()
	result, err := f.force(context.Background(), preview, "force-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != RemoteUpdateCompleted || result.PreviousOID != f.old || result.RemoteOID != f.tip || result.RecoveryExpiresAt == nil ||
		f.remoteOID("feat/x") != f.tip || gitTest(t, f.root, "rev-parse", "origin/feat/x") != f.tip || gitTest(t, f.root, "rev-parse", result.RecoveryRef) != f.old {
		t.Fatalf("result %+v", result)
	}
	again, err := f.force(context.Background(), preview, "force-1")
	if err != nil || again.OperationID != result.OperationID || again.Outcome != result.Outcome || again.RecoveryCommand != result.RecoveryCommand {
		t.Fatalf("repeated request: %+v, %v", again, err)
	}
	gitShell(t, f.root, result.RecoveryCommand)
	if f.remoteOID("feat/x") != f.old {
		t.Fatalf("recovery command left %s", f.remoteOID("feat/x"))
	}
}

func gitShell(t *testing.T, dir, command string) {
	t.Helper()
	// Run through Git so the shell inherits its test environment handling.
	gitTest(t, dir, "-c", "alias.run=!"+command, "run")
}

func TestRemoteBranchDelete(t *testing.T) {
	t.Parallel()
	f := newDivergedFixture(t, "feat/x")
	preview := f.previewDelete()
	if preview.ExpectedOID != f.old || preview.Remote != "origin" || preview.Target != "feat/x" || preview.PushURL != f.remote || preview.Unmerged == nil ||
		preview.Unmerged.Total != 1 || len(preview.Trackers) != 1 || preview.Trackers[0].Branch != "feat/x" || !slices.Equal(preview.Trackers[0].WorktreePaths, []string{f.root}) {
		t.Fatalf("preview %+v", preview)
	}
	if _, err := f.s.DeleteRemoteBranch(context.Background(), RemoteBranchDeleteRequest{RepositoryID: f.repo.ID, ConfirmationID: preview.ConfirmationID, AcknowledgeDelete: true}); !isSubkind(err, ErrBlocked) || f.remoteOID("feat/x") != f.old {
		t.Fatalf("unmerged commits not acknowledged: %v", err)
	}
	result, err := f.remove(context.Background(), f.previewDelete(), "delete-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != RemoteUpdateCompleted || f.remoteOID("feat/x") != "" || gitTest(t, f.root, "rev-parse", "feat/x") != f.tip ||
		gitConfig(t, f.root, "branch.feat/x.remote") != "origin" || gitTest(t, f.root, "rev-parse", result.RecoveryRef) != f.old {
		t.Fatalf("result %+v", result)
	}
	gitShell(t, f.root, result.RecoveryCommand)
	if f.remoteOID("feat/x") != f.old {
		t.Fatal("recovery command did not restore the branch")
	}

	// A merged branch needs no second acknowledgement.
	gitTest(t, f.root, "push", "-q", "origin", "main:refs/heads/merged")
	merged, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, "refs/remotes/origin/merged")
	if err != nil || merged.Unmerged == nil || merged.Unmerged.Total != 0 {
		t.Fatalf("merged preview %+v, %v", merged, err)
	}
	if done, err := f.s.DeleteRemoteBranch(context.Background(), RemoteBranchDeleteRequest{RepositoryID: f.repo.ID, ConfirmationID: merged.ConfirmationID, AcknowledgeDelete: true}); err != nil || done.Outcome != RemoteUpdateCompleted {
		t.Fatalf("merged delete %+v, %v", done, err)
	}
}

func TestRemoteUpdateNeverTouchesABranchThatMoved(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
		execute := run()
		theirs := f.overtake()
		result := execute("moved")
		if result.Outcome != RemoteUpdateMoved || result.RemoteOID != theirs || result.RemoteOIDKnown || result.RecoveryCommand != "" ||
			f.remoteOID("feat/x") != theirs || gitTest(t, f.root, "rev-parse", "origin/feat/x") != f.old {
			t.Fatalf("result %+v, remote %s", result, f.remoteOID("feat/x"))
		}
		// Repeating the request must not become a new attempt either.
		if again := execute("moved"); again.OperationID != result.OperationID || again.Outcome != RemoteUpdateMoved {
			t.Fatalf("repeated %+v", again)
		}
		// Only a fetch and a new look change what may be replaced.
		if stale := run()("still-stale"); stale.Outcome != RemoteUpdateMoved || f.remoteOID("feat/x") != theirs {
			t.Fatalf("second attempt without fetching %+v", stale)
		}
		gitTest(t, f.root, "fetch", "-q", "origin")
		if result := run()("reviewed"); result.Outcome != RemoteUpdateCompleted || result.PreviousOID != theirs {
			t.Fatalf("after fetching %+v", result)
		}
	})
}

// The server's own comparison is the last line: here the other push lands
// after the remote announced its refs to us.
func TestRemoteUpdateLosesTheRaceInsideThePush(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
		theirs := gitTest(t, f.remote, "-c", "user.name=other", "-c", "user.email=o@example.invalid", "commit-tree", "-p", f.old, "-m", "racing", f.old+"^{tree}")
		installGitHook(t, filepath.Join(f.root, ".git", "hooks"), "pre-push", fmt.Sprintf("git --git-dir=%s update-ref refs/heads/feat/x %s", shellQuoteArg(f.remote), theirs))
		result := run()("race")
		if result.Outcome != RemoteUpdateMoved || result.RemoteOID != theirs || f.remoteOID("feat/x") != theirs {
			t.Fatalf("result %+v, remote %s", result, f.remoteOID("feat/x"))
		}
	})
}

func TestRemoteUpdateOfADeletedOrRecreatedBranch(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
		execute := run()
		gitTest(t, f.remote, "update-ref", "-d", "refs/heads/feat/x")
		if result := execute(""); result.Outcome != RemoteUpdateMoved || result.RemoteOID != "" || !strings.Contains(result.Summary, "已被删除") || f.remoteOID("feat/x") != "" {
			t.Fatalf("deleted %+v", result)
		}
		execute = run()
		main := gitTest(t, f.remote, "rev-parse", "main")
		gitTest(t, f.remote, "update-ref", "refs/heads/feat/x", main)
		if result := execute(""); result.Outcome != RemoteUpdateMoved || result.RemoteOID != main || !result.RemoteOIDKnown || f.remoteOID("feat/x") != main {
			t.Fatalf("recreated %+v", result)
		}
	})
}

func TestRemoteUpdateRefusesWhatChangedSinceThePreview(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(f *divergedFixture){
		"fetched":       func(f *divergedFixture) { f.overtake(); gitTest(f.t, f.root, "fetch", "-q", "origin") },
		"local commit":  func(f *divergedFixture) { localCommit(f.t, f.root, "more") },
		"push URL":      func(f *divergedFixture) { gitTest(f.t, f.root, "remote", "set-url", "--push", "origin", f.root) },
		"second URL":    func(f *divergedFixture) { gitTest(f.t, f.root, "remote", "set-url", "--add", "origin", f.root) },
		"new upstream":  func(f *divergedFixture) { gitTest(f.t, f.root, "branch", "--set-upstream-to=origin/main") },
		"became mirror": func(f *divergedFixture) { gitTest(f.t, f.root, "config", "remote.origin.mirror", "true") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDivergedFixture(t, "feat/x")
			preview := f.previewForce()
			change(f)
			before := f.remoteOID("feat/x")
			if _, err := f.force(context.Background(), preview, "stale"); errorKind(err) != ErrConflict || f.remoteOID("feat/x") != before {
				t.Fatalf("error %v, remote %s", err, f.remoteOID("feat/x"))
			}
		})
	}
}

func TestRemoteUpdateIgnoresWideningConfiguration(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, wanted string, run func() func(string) RemoteUpdateResult) {
		gitTest(t, f.root, "branch", "private")
		gitTest(t, f.root, "tag", "-a", "-m", "annotated", "private-tag", f.tip)
		gitTest(t, f.remote, "config", "receive.advertisePushOptions", "true")
		options := filepath.Join(t.TempDir(), "options")
		installGitHook(t, filepath.Join(f.remote, "hooks"), "pre-receive", "echo \"$GIT_PUSH_OPTION_COUNT\" > "+shellQuoteArg(options))
		for key, value := range map[string]string{
			"push.default": "matching", "push.followTags": "true", "push.pushOption": "merge_request.create", "push.recurseSubmodules": "on-demand",
			"push.useForceIfIncludes": "true", "remote.origin.push": "+refs/heads/*:refs/heads/*", "remote.pushDefault": "elsewhere",
			"remote.origin.tagOpt": "--tags", "remote.origin.prune": "true",
		} {
			gitTest(t, f.root, "config", key, value)
		}
		main := f.remoteOID("main")
		if result := run()(""); result.Outcome != RemoteUpdateCompleted {
			t.Fatalf("result %+v", result)
		}
		want := "refs/heads/main " + main
		if wanted != "" {
			want = "refs/heads/feat/x " + wanted + "\n" + want
		}
		if got := gitTest(t, f.remote, "for-each-ref", "--format=%(refname) %(objectname)"); got != want {
			t.Fatalf("remote refs\n%s\nwant\n%s", got, want)
		}
		if data, err := os.ReadFile(options); err != nil || strings.TrimSpace(string(data)) != "" && strings.TrimSpace(string(data)) != "0" {
			t.Fatalf("push options sent: %q, %v", data, err)
		}
	})
}

func TestRemoteUpdateBlocksDestinationsItCannotGuarantee(t *testing.T) {
	t.Parallel()
	f := newDivergedFixture(t, "feat/x")
	other := filepath.Join(t.TempDir(), "other.git")
	gitTest(t, f.root, "clone", "-q", "--bare", f.remote, other)
	for _, tc := range []struct {
		name, code string
		set        [][]string
	}{
		{"two push URLs", "multiple_push_urls", [][]string{{"--add", "remote.origin.pushurl", f.remote}, {"--add", "remote.origin.pushurl", other}}},
		{"two URLs", "multiple_push_urls", [][]string{{"--add", "remote.origin.url", other}}},
		{"mirror", "mirror", [][]string{{"remote.origin.mirror", "yes"}}},
		{"helper URL", "transport", [][]string{{"remote.origin.pushurl", "ext::sh -c x"}}},
		{"unknown scheme", "transport", [][]string{{"remote.origin.pushurl", "custom://host/x"}}},
		{"vcs helper", "transport", [][]string{{"remote.origin.vcs", "hg"}}},
	} {
		saved, err := os.ReadFile(filepath.Join(f.root, ".git", "config"))
		if err != nil {
			t.Fatal(err)
		}
		for _, args := range tc.set {
			gitTest(t, f.root, append([]string{"config"}, args...)...)
		}
		if p := f.previewForce(); !slices.Contains(issueCodes(p.Blockers), tc.code) || p.ConfirmationID != "" {
			t.Errorf("%s: force push %+v", tc.name, p.Blockers)
		}
		if p := f.previewDelete(); !slices.Contains(issueCodes(p.Blockers), tc.code) || p.ConfirmationID != "" {
			t.Errorf("%s: delete %+v", tc.name, p.Blockers)
		}
		putFile(t, filepath.Join(f.root, ".git", "config"), string(saved))
	}

	// pushInsteadOf redirects: the preview names the real destination, whose
	// state decides.
	gitTest(t, f.root, "config", "url."+other+".pushInsteadOf", f.remote)
	gitTest(t, other, "update-ref", "refs/heads/feat/x", f.remoteOID("main"))
	preview := f.previewForce()
	if preview.PushURL != other || !slices.Contains(issueCodes(preview.Warnings), "push_url_differs") {
		t.Fatalf("redirected preview %+v", preview)
	}
	result, err := f.force(context.Background(), preview, "")
	if err != nil || result.Outcome != RemoteUpdateMoved || result.RemoteOID != f.remoteOID("main") || f.remoteOID("feat/x") != f.old {
		t.Fatalf("redirected result %+v, %v", result, err)
	}
}

func TestRemoteUpdateRefusals(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
		refused := func(what, text string) {
			t.Helper()
			result := run()("")
			if result.Outcome != RemoteUpdateRejected || !strings.Contains(result.Summary, text) || strings.Contains(result.Summary, "secret") ||
				result.RecoveryCommand != "" || f.remoteOID("feat/x") != f.old || gitTest(t, f.root, "rev-parse", "origin/feat/x") != f.old {
				t.Fatalf("%s: %+v", what, result)
			}
		}
		hooks := filepath.Join(f.root, ".git", "hooks")
		installGitHook(t, hooks, "pre-push", "echo 'blocked by https://user:secret@example.invalid/ci' >&2\nexit 1")
		refused("pre-push", "被 pre-push 钩子拒绝")
		if err := os.Remove(filepath.Join(hooks, "pre-push")); err != nil {
			t.Fatal(err)
		}
		gitTest(t, f.remote, "config", "receive.denyNonFastForwards", "true")
		gitTest(t, f.remote, "config", "receive.denyDeletes", "true")
		refused("server configuration", pushRejectedText)
		gitTest(t, f.remote, "config", "--unset", "receive.denyNonFastForwards")
		gitTest(t, f.remote, "config", "--unset", "receive.denyDeletes")
		installGitHook(t, filepath.Join(f.remote, "hooks"), "pre-receive", "echo 'protected branch' >&2\nexit 1")
		refused("server hook", pushRejectedText)
	})
}

func TestRemoteUpdateReadsTheRemoteWhenTheAnswerIsLost(t *testing.T) {
	t.Parallel()
	t.Run("applied", func(t *testing.T) {
		t.Parallel()
		eachUpdate(t, func(t *testing.T, f *divergedFixture, wanted string, run func() func(string) RemoteUpdateResult) {
			execute := run()
			// The server dies between updating the branch and reporting it.
			installGitHook(t, filepath.Join(f.remote, "hooks"), "reference-transaction", `[ "$1" = committed ] && kill -9 $PPID; exit 0`)
			result := execute("lost")
			if result.Outcome != RemoteUpdateCompleted || f.remoteOID("feat/x") != wanted || !strings.Contains(result.Summary, "已读取远端确认") {
				t.Fatalf("result %+v, remote %q", result, f.remoteOID("feat/x"))
			}
			if got := gitTest(t, f.root, "for-each-ref", "--format=%(objectname)", "refs/remotes/origin/feat/x"); got != wanted {
				t.Fatalf("tracking ref %q, want %q", got, wanted)
			}
		})
	})
	t.Run("not applied", func(t *testing.T) {
		t.Parallel()
		eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
			execute := run()
			installGitHook(t, filepath.Join(f.remote, "hooks"), "pre-receive", "kill -9 $PPID")
			result := execute("")
			if result.Outcome != RemoteUpdateUncertain || result.RemoteOID != f.old || result.RecoveryCommand == "" || f.remoteOID("feat/x") != f.old {
				t.Fatalf("result %+v", result)
			}
		})
	})
	t.Run("remote gone", func(t *testing.T) {
		t.Parallel()
		eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, run func() func(string) RemoteUpdateResult) {
			execute := run()
			if err := os.Rename(f.remote, f.remote+".away"); err != nil {
				t.Fatal(err)
			}
			if result := execute(""); result.Outcome != RemoteUpdateUncertain || result.RemoteOID != "" {
				t.Fatalf("result %+v", result)
			}
		})
	})
}

func TestRemoteUpdateProtectedBranches(t *testing.T) {
	t.Parallel()
	f := newDivergedFixture(t, "release")
	gitTest(t, f.root, "remote", "set-head", "origin", "release")
	preview := f.previewForce()
	if preview.Protection != ProtectedDefault || !slices.Contains(issueCodes(preview.Warnings), "protected") {
		t.Fatalf("default branch %+v", preview)
	}
	for _, name := range []string{"", "Release", "origin/release"} {
		if _, err := f.s.ForcePush(context.Background(), ForcePushRequest{RepositoryID: f.repo.ID, ConfirmationID: f.previewForce().ConfirmationID, AcknowledgeReplaced: true, BranchName: name}); !isSubkind(err, ErrBlocked) || f.remoteOID("release") != f.old {
			t.Fatalf("typed %q: %v", name, err)
		}
	}
	if deletion := f.previewDelete(); deletion.Protection != ProtectedDefault || !slices.Contains(issueCodes(deletion.Blockers), "protected") || deletion.ConfirmationID != "" {
		t.Fatalf("default branch deletion %+v", deletion)
	}
	// main stays blocked by its name although another branch is the default.
	if deletion, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, "refs/remotes/origin/main"); err != nil || deletion.Protection != ProtectedByName || !slices.Contains(issueCodes(deletion.Blockers), "protected") {
		t.Fatalf("main deletion %+v, %v", deletion, err)
	}
	if _, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, "refs/remotes/origin/HEAD"); errorKind(err) != ErrNotFound {
		t.Fatalf("remote HEAD: %v", err)
	}
	result, err := f.s.ForcePush(context.Background(), ForcePushRequest{RepositoryID: f.repo.ID, ConfirmationID: f.previewForce().ConfirmationID, AcknowledgeReplaced: true, BranchName: "release"})
	if err != nil || result.Outcome != RemoteUpdateCompleted || f.remoteOID("release") != f.tip {
		t.Fatalf("typed name %+v, %v", result, err)
	}
}

func TestRemoteUpdateOfAnUnknownCommit(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, _ string, _ func() func(string) RemoteUpdateResult) {
		theirs := f.overtake()
		putFile(t, filepath.Join(f.root, ".git", "refs", "remotes", "origin", "feat", "x"), theirs+"\n")
		force, deletion := f.previewForce(), f.previewDelete()
		if force.Replaced != nil || force.ExpectedOID != theirs || force.Pushing.Total != 1 || !slices.Contains(issueCodes(force.Warnings), "remote_unknown") ||
			deletion.Unmerged != nil || deletion.ExpectedOID != theirs || !slices.Contains(issueCodes(deletion.Warnings), "remote_unknown") {
			t.Fatalf("previews %+v\n%+v", force, deletion)
		}
		if _, err := f.s.ForcePush(context.Background(), ForcePushRequest{RepositoryID: f.repo.ID, ConfirmationID: force.ConfirmationID, AcknowledgeReplaced: true}); !isSubkind(err, ErrBlocked) {
			t.Fatalf("force push without acknowledging the unknown: %v", err)
		}
		if _, err := f.s.DeleteRemoteBranch(context.Background(), RemoteBranchDeleteRequest{RepositoryID: f.repo.ID, ConfirmationID: deletion.ConfirmationID, AcknowledgeDelete: true}); !isSubkind(err, ErrBlocked) {
			t.Fatalf("deletion without acknowledging the unknown: %v", err)
		}
		if strings.Contains(t.Name(), GitOpForcePush) {
			result, err := f.force(context.Background(), f.previewForce(), "")
			if err != nil || result.Outcome != RemoteUpdateCompleted || result.RecoveryRef != "" || result.RecoveryCommand != "" || result.RecoveryExpiresAt != nil || f.remoteOID("feat/x") != f.tip {
				t.Fatalf("result %+v, %v", result, err)
			}
		}
	})
}

func TestRemoteUpdateOddNames(t *testing.T) {
	t.Parallel()
	for _, branch := range []string{"feat/$(touch pwned)`x`;'\"&|", "+plus", "refs/heads/nested", "分支/é", "origin/x", "#hash", "a=b,c"} {
		branch = strings.ReplaceAll(branch, "touch pwned", "touch${IFS}pwned")
		t.Run(branch, func(t *testing.T) {
			t.Parallel()
			f := newDivergedFixture(t, branch)
			// Same ending as the target, for reading the remote back.
			gitTest(t, f.remote, "update-ref", "refs/heads/zz/refs/heads/"+branch, f.remoteOID("main"))
			result, err := f.force(context.Background(), f.previewForce(), "")
			if err != nil || result.Outcome != RemoteUpdateCompleted || f.remoteOID(branch) != f.tip {
				t.Fatalf("force push %+v, %v", result, err)
			}
			gitShell(t, f.root, result.RecoveryCommand)
			gitTest(t, f.root, "fetch", "-q", "origin")
			if f.remoteOID(branch) != f.old {
				t.Fatalf("recovery %q left %s", result.RecoveryCommand, f.remoteOID(branch))
			}
			result, err = f.remove(context.Background(), f.previewDelete(), "")
			if err != nil || result.Outcome != RemoteUpdateCompleted || f.remoteOID(branch) != "" || f.remoteOID("zz/refs/heads/"+branch) == "" {
				t.Fatalf("delete %+v, %v", result, err)
			}
			if _, err := os.Stat(filepath.Join(f.root, "pwned")); err == nil {
				t.Fatal("branch name reached a shell")
			}
		})
	}
}

func TestRemoteBranchDeleteFollowsFetchRefspecs(t *testing.T) {
	t.Parallel()
	f := newDivergedFixture(t, "feat/x")
	gitTest(t, f.root, "config", "remote.origin.fetch", "+refs/heads/feat/*:refs/remotes/mine/*")
	gitTest(t, f.root, "fetch", "-q", "origin")
	preview, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, "refs/remotes/mine/x")
	if err != nil || preview.Remote != "origin" || preview.Target != "feat/x" {
		t.Fatalf("mapped preview %+v, %v", preview, err)
	}
	// Left over from the former refspec: nothing says what it mirrors now.
	if stale := f.previewDelete(); stale.ConfirmationID != "" || !slices.Contains(issueCodes(stale.Blockers), issueRemote) {
		t.Fatalf("unmapped ref %+v", stale)
	}
	gitTest(t, f.root, "remote", "add", "fork", f.root)
	gitTest(t, f.root, "config", "remote.fork.fetch", "+refs/heads/*:refs/remotes/mine/*")
	if ambiguous, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, "refs/remotes/mine/x"); err != nil || !slices.Contains(issueCodes(ambiguous.Blockers), issueRemote) {
		t.Fatalf("ambiguous ref %+v, %v", ambiguous, err)
	}
	for _, ref := range []string{"origin/feat/x", "refs/heads/feat/x", "--delete"} {
		if _, err := f.s.PreviewRemoteBranchDelete(context.Background(), f.repo.ID, ref); errorKind(err) != ErrInvalid {
			t.Errorf("%s: %v", ref, err)
		}
	}
}

func TestForcePushNeedsADivergedBranch(t *testing.T) {
	t.Parallel()
	f := newDivergedFixture(t, "feat/x")
	expect := func(branch, code string) {
		t.Helper()
		preview, err := f.s.PreviewForcePush(context.Background(), f.repo.ID, branch)
		if err != nil || preview.ConfirmationID != "" || !slices.Contains(issueCodes(preview.Blockers), code) {
			t.Errorf("%s: %+v, %v", branch, preview.Blockers, err)
		}
	}
	expect("main", issueSame)
	gitTest(t, f.root, "branch", "--no-track", "new")
	expect("new", issueUpstream)
	gitTest(t, f.root, "reset", "-q", "--soft", f.old+"^")
	expect("feat/x", "not_diverged")
	gitTest(t, f.root, "reset", "-q", "--soft", f.old)
	localCommit(t, f.root, "ahead")
	expect("feat/x", "not_diverged")
	gitTest(t, f.root, "update-ref", "-d", "refs/remotes/origin/feat/x")
	expect("feat/x", issueGone)
}

func TestRemoteUpdateSurvivesARestart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		key  any
		want string
	}{
		"after Git":  {afterOperationGitHookKey{}, RemoteUpdateCompleted},
		"before Git": {beforeOperationGitHookKey{}, RemoteUpdateUncertain},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDivergedFixture(t, "feat/x")
			preview := f.previewForce()
			crash := context.WithValue(context.Background(), tc.key, func(string) bool { return false })
			if _, err := f.force(crash, preview, "crash"); err == nil {
				t.Fatal("no simulated crash")
			}
			remote := f.remoteOID("feat/x")
			f.s.Close()
			f.s, _ = testService(t, f.state, f.root)
			result, err := f.force(context.Background(), preview, "crash")
			if err != nil || result.Outcome != tc.want || f.remoteOID("feat/x") != remote || result.RecoveryCommand == "" {
				t.Fatalf("after restart %+v, %v", result, err)
			}
		})
	}
}

func TestRemoteUpdateHoldsNoGateAndLeasesExactly(t *testing.T) {
	t.Parallel()
	eachUpdate(t, func(t *testing.T, f *divergedFixture, wanted string, run func() func(string) RemoteUpdateResult) {
		calls := injectGitFault(t, f.s, gitFault{})
		execute := run()
		installGitHook(t, filepath.Join(f.root, ".git", "hooks"), "pre-push", "sleep 0.5")
		done := make(chan struct{})
		go func() { execute(""); close(done) }()
		time.Sleep(200 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := f.s.Refresh(ctx, f.repo.ID); err != nil {
			t.Errorf("snapshot during the push: %v", err)
		}
		<-done
		pushes := 0
		for _, call := range calls() {
			if !strings.Contains(call, " push --porcelain ") {
				continue
			}
			pushes++
			want := "--force-with-lease=refs/heads/feat/x:" + f.old + " --end-of-options origin " + wanted + ":refs/heads/feat/x"
			if !strings.HasSuffix(strings.TrimSpace(call), want) || strings.Contains(call, "--force ") || strings.Contains(call, "--no-verify") || strings.Contains(call, " +") {
				t.Errorf("argv %q", call)
			}
		}
		if pushes != 1 {
			t.Errorf("%d pushes", pushes)
		}
	})
}

func TestRemoteUpdateGitFaults(t *testing.T) {
	t.Parallel()
	isolateGit(t)
	sweepGitFaults(t, "push --porcelain", func(t *testing.T, fault gitFault) []string {
		f := newDivergedFixture(t, "feat/x")
		calls := injectGitFault(t, f.s, fault)
		preview, err := f.s.PreviewForcePush(context.Background(), f.repo.ID, "feat/x")
		if err != nil || preview.ConfirmationID == "" {
			return calls()
		}
		result, err := f.force(context.Background(), preview, "fault")
		remote := f.remoteOID("feat/x")
		switch {
		case err != nil || result.Outcome == RemoteUpdateFailed || result.Outcome == RemoteUpdateRejected || result.Outcome == RemoteUpdateMoved:
			if remote != f.old {
				t.Fatalf("reported %+v, %v but the remote is at %s", result, err, remote)
			}
		case result.Outcome == RemoteUpdateCompleted:
			if remote != f.tip || gitTest(t, f.root, "rev-parse", result.RecoveryRef) != f.old {
				t.Fatalf("reported %+v but the remote is at %s", result, remote)
			}
		}
		return calls()
	})
}
