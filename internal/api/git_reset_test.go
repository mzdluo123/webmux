package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
)

func TestGitUndoCommitAndResetAPI(t *testing.T) {
	env := newGitAPITestEnv(t)
	gitURL := "/api/repositories/" + env.repo.ID + "/git"
	wtURL := "/api/repositories/" + env.repo.ID + "/worktrees/" + env.mainWT.ID + "/git"
	for _, path := range []string{"/undo-commit-preview", "/undo-commit", "/reset-preview", "/reset"} {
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
	file := filepath.Join(env.root, "undo.txt")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := env.gitOut(env.root, "rev-parse", "HEAD")
	write("one\n")
	env.gitOut(env.root, "add", "undo.txt")
	env.gitOut(env.root, "commit", "-m", "feat: undo me", "-m", "why")
	tip := env.gitOut(env.root, "rev-parse", "HEAD")

	var preview contract.GitResetPreview
	post("/undo-commit-preview", contract.GitUndoCommitPreviewRequest{}, 200, &preview)
	if preview.Kind != "undo_commit" || preview.HeadOID != tip || preview.TargetOID != base || preview.Draft == nil || preview.Draft.State != "empty" {
		t.Fatalf("undo preview %+v", preview)
	}
	var undone contract.GitResetResult
	post("/undo-commit", contract.GitUndoCommitRequest{ConfirmationID: preview.ConfirmationID, ClientRequestID: "undo-1"}, 200, &undone)
	if undone.HeadOID != base || undone.DraftOutcome != "restored" || env.gitOut(env.root, "rev-parse", undone.RecoveryRef) != tip {
		t.Fatalf("undo result %+v", undone)
	}
	var draft contract.GitCommitDraft
	if err := json.Unmarshal(env.doJSON("GET", wtURL+"/commit-draft", nil, 200), &draft); err != nil || draft.Subject != "feat: undo me" || draft.Body != "why" {
		t.Fatalf("draft %+v (%v)", draft, err)
	}

	hard := contract.GitResetPreviewRequest{TargetOID: base, Mode: "hard"}
	var conflict contract.GitConflict
	post("/reset-preview", hard, 200, &preview)
	post("/reset", contract.GitResetRequest{ConfirmationID: preview.ConfirmationID}, 409, &conflict)
	if conflict.Reason != "blocked" {
		t.Fatalf("hard reset without acknowledgement: %+v", conflict)
	}
	post("/reset-preview", hard, 200, &preview)
	write("edited after the preview\n")
	post("/reset", contract.GitResetRequest{ConfirmationID: preview.ConfirmationID, AcknowledgeHard: true}, 409, &conflict)
	if conflict.Reason != "stale" {
		t.Fatalf("hard reset after an edit: %+v", conflict)
	}
	post("/reset-preview", hard, 200, &preview)
	var reset contract.GitResetResult
	post("/reset", contract.GitResetRequest{ConfirmationID: preview.ConfirmationID, ClientRequestID: "reset-1", AcknowledgeHard: true}, 200, &reset)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file survived the hard reset: %v", err)
	}

	var op contract.GitOperation
	if err := json.Unmarshal(env.doJSON("GET", gitURL+"/operations/"+reset.OperationID, nil, 200), &op); err != nil {
		t.Fatal(err)
	}
	if op.Kind != "reset" || op.Preview.ResetMode != "hard" || op.RecoveryRef != reset.RecoveryRef || op.SnapshotRef == "" || op.SnapshotRef != reset.SnapshotRef || op.RecoveryCommand != reset.RecoveryCommand {
		t.Fatalf("operation %+v", op)
	}
	if got := env.gitOut(env.root, "show", op.SnapshotRef+":undo.txt"); got != "edited after the preview" {
		t.Fatalf("snapshot holds %q", got)
	}

	for _, body := range []any{
		contract.GitResetPreviewRequest{TargetOID: base, Mode: "merge"},
		contract.GitResetPreviewRequest{TargetOID: "main", Mode: "soft"},
	} {
		env.doJSON("POST", wtURL+"/reset-preview", body, 400)
	}
	env.doJSON("POST", wtURL+"/reset-preview", contract.GitResetPreviewRequest{TargetOID: "0123456789abcdef0123456789abcdef01234567", Mode: "soft"}, 404)
}
