package api

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
)

func TestGitForcePushAndRemoteBranchDeleteAPI(t *testing.T) {
	env := newGitAPITestEnv(t)
	base := "/api/repositories/" + env.repo.ID + "/git"
	for _, path := range []string{"/force-push-preview", "/force-push", "/remote-branch-delete-preview", "/remote-branch-delete"} {
		unauthorized := env.doRaw("POST", base+path, "{}", nil, "")
		unauthorized.Body.Close()
		foreign := env.doRaw("POST", base+path, "{}", map[string]string{"Authorization": "Bearer secret", "Origin": "https://evil.example"}, "")
		foreign.Body.Close()
		if unauthorized.StatusCode != 401 || foreign.StatusCode != 403 {
			t.Fatalf("%s: without token %d, foreign origin %d", path, unauthorized.StatusCode, foreign.StatusCode)
		}
	}
	post := func(path string, body any, status int, out any) {
		t.Helper()
		if err := json.Unmarshal(env.doJSON("POST", base+path, body, status), out); err != nil {
			t.Fatal(err)
		}
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	env.gitOut(env.root, "init", "--bare", remote)
	env.gitOut(env.root, "remote", "add", "lease", remote)
	commit := func(message string) string {
		return env.gitOut(env.root, "commit-tree", "-p", "HEAD", "-m", message, "HEAD^{tree}")
	}
	old, tip := commit("published"), commit("rewritten")
	env.gitOut(env.root, "branch", "topic", old)
	env.gitOut(env.root, "push", "-u", "lease", "topic")
	env.gitOut(env.root, "branch", "-f", "topic", tip)
	tipOf := func() string {
		return env.gitOut(remote, "for-each-ref", "--format=%(objectname)", "refs/heads/topic")
	}

	var preview contract.GitForcePushPreview
	post("/force-push-preview", contract.GitForcePushPreviewRequest{Branch: "topic"}, 200, &preview)
	if preview.ExpectedOID != old || preview.Commit != tip || preview.Replaced == nil || preview.Replaced.Total != 1 {
		t.Fatalf("preview %+v", preview)
	}
	var conflict contract.GitConflict
	post("/force-push", contract.GitForcePushRequest{ConfirmationID: preview.ConfirmationID}, 409, &conflict)
	if conflict.Reason != "blocked" || tipOf() != old {
		t.Fatalf("unacknowledged %+v", conflict)
	}
	post("/force-push-preview", contract.GitForcePushPreviewRequest{Branch: "topic"}, 200, &preview)
	var result contract.GitRemoteUpdateResult
	post("/force-push", contract.GitForcePushRequest{ConfirmationID: preview.ConfirmationID, ClientRequestID: "force-1", AcknowledgeReplaced: true}, 200, &result)
	if result.Outcome != "completed" || tipOf() != tip || result.RecoveryRef == "" {
		t.Fatalf("result %+v", result)
	}

	var deletion contract.GitRemoteBranchDeletePreview
	post("/remote-branch-delete-preview", contract.GitRemoteBranchDeletePreviewRequest{TrackingRef: "refs/remotes/lease/topic"}, 200, &deletion)
	env.gitOut(remote, "update-ref", "refs/heads/topic", old)
	post("/remote-branch-delete", contract.GitRemoteBranchDeleteRequest{ConfirmationID: deletion.ConfirmationID, ClientRequestID: "delete-1", AcknowledgeDelete: true}, 200, &result)
	if result.Outcome != "remote_moved" || result.RemoteOID != old || tipOf() != old {
		t.Fatalf("moved %+v", result)
	}
	var op contract.GitOperation
	if err := json.Unmarshal(env.doJSON("GET", base+"/operations/"+result.OperationID, nil, 200), &op); err != nil {
		t.Fatal(err)
	}
	if op.Kind != "remote_branch_delete" || op.Status != "failed" || op.Preview.ExpectedOID != tip {
		t.Fatalf("operation %+v", op)
	}
	env.doJSON("POST", base+"/remote-branch-delete-preview", contract.GitRemoteBranchDeletePreviewRequest{TrackingRef: "lease/topic"}, 400)
	env.doJSON("POST", base+"/remote-branch-delete-preview", contract.GitRemoteBranchDeletePreviewRequest{TrackingRef: "refs/remotes/lease/none"}, 404)
	env.doJSON("POST", base+"/force-push-preview", contract.GitForcePushPreviewRequest{Branch: "--all"}, 400)
}
