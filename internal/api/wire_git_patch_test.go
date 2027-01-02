package api

import (
	"encoding/base64"
	"os"
	"path/filepath"

	"github.com/rainchan/webmux/internal/contract"
)

// wireGitPatch pins the patch export and import, shelf and changelist
// contracts (#552).
func wireGitPatch(f *wireFixture) {
	repository := f.call("repository-register-patch", "POST", "/api/repositories", map[string]string{"path": f.root}, 201)
	repoID := str(repository, "id")
	wtID := str(field(repository, "worktrees").([]any)[0], "id")
	shelves := "/api/repositories/" + repoID + "/git/shelves"
	base := "/api/repositories/" + repoID + "/worktrees/" + wtID + "/git"
	path := filepath.Join(f.root, "sub", "b.txt")
	edit := func(content string) contract.GitChangeSelection {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			f.t.Fatal(err)
		}
		diff := f.call("git-staging-diff-patch", "GET", base+"/staging/diff?area=unstaged&path=sub/b.txt", nil, 200)
		return contract.GitChangeSelection{Identities: []contract.GitStageFileIdentity{decodeIdentity(f, field(diff, "identity"))}}
	}

	selection := edit("bee\nshelved\n")
	exported := f.call("git-patch-export", "POST", base+"/patch-export", selection, 200)
	preview := f.call("git-shelf-preview", "POST", base+"/shelf-preview", selection, 200)
	created := f.call("git-shelf-create", "POST", base+"/shelf", contract.GitPatchWriteRequest{
		ConfirmationID: str(preview, "confirmationId"), PatchSHA256: str(preview, "patchSha256"),
		ClientRequestID: "wire-shelf-1", Name: "半成品",
	}, 200)
	shelfID := str(field(created, "shelf"), "id")
	f.call("git-shelves", "GET", shelves, nil, 200)
	f.call("git-shelf-detail", "GET", shelves+"/"+shelfID, nil, 200)

	back := f.call("git-shelf-apply-preview", "POST", base+"/shelf-apply-preview", contract.GitShelfApplyPreviewRequest{ShelfID: shelfID}, 200)
	f.call("git-shelf-apply", "POST", base+"/shelf-apply", contract.GitPatchWriteRequest{
		ConfirmationID: str(back, "confirmationId"), PatchSHA256: str(back, "patchSha256"),
		ClientRequestID: "wire-shelf-2", KeepEntry: true,
	}, 200)
	f.call("git-shelf-delete", "POST", shelves+"/"+shelfID+"/delete", contract.GitShelfDeleteRequest{
		PatchSHA256: str(back, "patchSha256"), ClientRequestID: "wire-shelf-3",
	}, 200)
	f.call("error-404-git-shelf", "GET", shelves+"/"+shelfID, nil, 404)

	f.git("checkout", "--", "sub/b.txt")
	imported := f.call("git-patch-preview", "POST", base+"/patch-preview", contract.GitPatchPreviewRequest{
		PatchBase64: str(exported, "patchBase64"), UpdateIndex: true,
	}, 200)
	f.call("git-patch-apply", "POST", base+"/patch-apply", contract.GitPatchWriteRequest{
		ConfirmationID: str(imported, "confirmationId"), PatchSHA256: str(imported, "patchSha256"), ClientRequestID: "wire-patch-1",
	}, 200)
	f.call("error-400-git-patch", "POST", base+"/patch-preview", contract.GitPatchPreviewRequest{
		PatchBase64: base64.StdEncoding.EncodeToString([]byte("not a patch\n")),
	}, 400)

	f.call("git-changelists", "GET", base+"/changelists", nil, 200)
	f.call("git-changelists-update", "PUT", base+"/changelists", contract.GitChangelistsRequest{
		Lists: []contract.GitChangelistInput{{Name: "登录修复", Paths: []string{"sub/b.txt", "a.txt"}}},
	}, 200)
	f.call("error-409-git-changelists-stale", "PUT", base+"/changelists", contract.GitChangelistsRequest{Lists: []contract.GitChangelistInput{}}, 409)
}
