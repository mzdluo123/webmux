package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/workspace"
)

func TestGitPatchAndShelfAPI(t *testing.T) {
	env := newGitAPITestEnv(t)
	shelves := "/api/repositories/" + env.repo.ID + "/git/shelves"
	base := "/api/repositories/" + env.repo.ID + "/worktrees/" + env.mainWT.ID + "/git"

	for _, call := range [][2]string{
		{"GET", shelves}, {"GET", shelves + "/x"}, {"GET", shelves + "/x/patch"}, {"POST", shelves + "/x/delete"},
		{"POST", base + "/patch-export"}, {"POST", base + "/shelf-preview"}, {"POST", base + "/shelf"},
		{"POST", base + "/shelf-apply-preview"}, {"POST", base + "/shelf-apply"},
		{"POST", base + "/patch-preview"}, {"POST", base + "/patch-apply"},
		{"GET", base + "/changelists"}, {"PUT", base + "/changelists"},
	} {
		anonymous := env.doRaw(call[0], call[1], "{}", nil, "")
		anonymous.Body.Close()
		if anonymous.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s without token: %d", call[0], call[1], anonymous.StatusCode)
		}
		foreign := env.doRaw(call[0], call[1], "{}", map[string]string{"Authorization": "Bearer secret", "Origin": "https://evil.example"}, "")
		foreign.Body.Close()
		if call[0] != "GET" && foreign.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s from another origin: %d", call[0], call[1], foreign.StatusCode)
		}
	}

	decode := func(data []byte, value any) {
		t.Helper()
		if err := json.Unmarshal(data, value); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(env.root, "shelf.txt")
	if err := os.WriteFile(file, []byte("unsaved work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var diff contract.GitStagingFileDiff
	decode(env.doJSON("GET", base+"/staging/diff?area=unstaged&path=shelf.txt", nil, 200), &diff)
	selection := contract.GitChangeSelection{Identities: []contract.GitStageFileIdentity{diff.Identity}}

	var exported contract.GitPatchExport
	decode(env.doJSON("POST", base+"/patch-export", selection, 200), &exported)
	patch, err := base64.StdEncoding.DecodeString(exported.PatchBase64)
	if err != nil || len(patch) != exported.SizeBytes || !strings.Contains(string(patch), "+unsaved work") {
		t.Fatalf("export: %+v %v", exported, err)
	}

	var preview contract.GitPatchPreview
	decode(env.doJSON("POST", base+"/shelf-preview", selection, 200), &preview)
	request := contract.GitPatchWriteRequest{ConfirmationID: preview.ConfirmationID, PatchSHA256: preview.PatchSHA256, ClientRequestID: "shelf", Name: "草稿"}
	var created, repeated contract.GitPatchWriteResult
	decode(env.doJSON("POST", base+"/shelf", request, 200), &created)
	decode(env.doJSON("POST", base+"/shelf", request, 200), &repeated)
	if created.Shelf == nil || repeated.OperationID != created.OperationID {
		t.Fatalf("retry created another operation: %+v %+v", created, repeated)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("shelved file still present: %v", err)
	}
	var operation contract.GitOperation
	decode(env.doJSON("GET", "/api/repositories/"+env.repo.ID+"/git/operations/"+created.OperationID, nil, 200), &operation)
	if operation.Kind != "shelf_create" || operation.Status != "succeeded" {
		t.Fatalf("operation: %+v", operation)
	}

	// A preview made before the file reappeared is refused with 409 stale.
	decode(env.doJSON("POST", base+"/shelf-apply-preview", contract.GitShelfApplyPreviewRequest{ShelfID: created.Shelf.ID}, 200), &preview)
	if err := os.WriteFile(file, []byte("agent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var conflict contract.GitConflict
	decode(env.doJSON("POST", base+"/shelf-apply", contract.GitPatchWriteRequest{ConfirmationID: preview.ConfirmationID, PatchSHA256: preview.PatchSHA256}, 409), &conflict)
	if conflict.Reason != "stale" {
		t.Fatalf("conflict: %+v", conflict)
	}
	if data, _ := os.ReadFile(file); string(data) != "agent\n" {
		t.Fatalf("agent file overwritten: %q", data)
	}

	// The request limits fit the documented maxima and nothing larger.
	full := base64.StdEncoding.EncodeToString(make([]byte, workspace.MaxPatchBytes))
	if body := string(env.doJSON("POST", base+"/patch-preview", contract.GitPatchPreviewRequest{PatchBase64: full}, 400)); strings.Contains(body, "过大") {
		t.Fatalf("largest patch did not reach validation: %s", body)
	}
	if body := string(env.doJSON("POST", base+"/patch-preview", contract.GitPatchPreviewRequest{PatchBase64: full + full}, 400)); !strings.Contains(body, "过大") {
		t.Fatalf("oversized body: %s", body)
	}
}
