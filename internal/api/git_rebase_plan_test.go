package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
)

func TestGitRebasePlanAPI(t *testing.T) {
	env := newGitAPITestEnv(t)
	wtURL := "/api/repositories/" + env.repo.ID + "/worktrees/" + env.mainWT.ID + "/git"
	for _, path := range []string{"/rebase-plan-preview", "/rebase-plan"} {
		unauthorized := env.doRaw("POST", wtURL+path, "{}", nil, "")
		unauthorized.Body.Close()
		foreign := env.doRaw("POST", wtURL+path, "{}", map[string]string{"Authorization": "Bearer secret", "Origin": "https://evil.example"}, "")
		foreign.Body.Close()
		if unauthorized.StatusCode != 401 || foreign.StatusCode != 403 {
			t.Fatalf("%s: without token %d, foreign origin %d", path, unauthorized.StatusCode, foreign.StatusCode)
		}
	}
	post := func(path string, body any, status int, out any) {
		t.Helper()
		if err := json.Unmarshal(env.doJSON("POST", wtURL+path, body, status), out); err != nil {
			t.Fatal(err)
		}
	}
	base := env.gitOut(env.root, "rev-parse", "HEAD")
	var oids []string
	for _, content := range []string{"one\n", "two\n"} {
		if err := os.WriteFile(filepath.Join(env.root, "plan.txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		env.gitOut(env.root, "add", "plan.txt")
		env.gitOut(env.root, "commit", "-m", "write "+strings.TrimSpace(content))
		oids = append(oids, env.gitOut(env.root, "rev-parse", "HEAD"))
	}

	var preview contract.GitRebasePlanPreview
	post("/rebase-plan-preview", contract.GitRebasePlanPreviewRequest{BaseOID: base}, 200, &preview)
	if len(preview.Commits) != 2 || preview.Commits[0].Hash != oids[0] || preview.HeadOID != oids[1] || preview.ConfirmationID == "" {
		t.Fatalf("preview %+v", preview)
	}
	// Longer than an ordinary JSON body may be.
	message := "both\n\n" + strings.Repeat("说明\n", 8<<10/7*3)
	var result contract.GitDivergenceResult
	post("/rebase-plan", contract.GitRebasePlanRequest{ConfirmationID: preview.ConfirmationID, ClientRequestID: "plan-1", AcknowledgePushed: true, Steps: []contract.GitRebasePlanStep{
		{OID: oids[0], Action: "pick", Message: message}, {OID: oids[1], Action: "squash"},
	}}, 200, &result)
	if result.Outcome != "completed" || result.PreviousHeadOID != oids[1] || result.RecoveryExpiresAt == nil || env.gitOut(env.root, "log", "--format=%s", base+"..") != "both" {
		t.Fatalf("result %+v", result)
	}

	var op contract.GitOperation
	if err := json.Unmarshal(env.doJSON("GET", "/api/repositories/"+env.repo.ID+"/git/operations/"+result.OperationID, nil, 200), &op); err != nil {
		t.Fatal(err)
	}
	if op.Kind != "interactive_rebase" || op.Status != "succeeded" || op.RecoveryCommand != result.RecoveryCommand {
		t.Fatalf("operation %+v", op)
	}
	env.doJSON("POST", wtURL+"/rebase-plan-preview", contract.GitRebasePlanPreviewRequest{BaseOID: "main"}, 400)
	env.doJSON("POST", wtURL+"/rebase-plan-preview", contract.GitRebasePlanPreviewRequest{BaseOID: strings.Repeat("0", 40)}, 404)
}
