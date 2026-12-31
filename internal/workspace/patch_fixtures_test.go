package workspace

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// patchRepo is a real repository with a service whose state survives reopen.
type patchRepo struct {
	t     *testing.T
	dir   string
	state string
	s     *Service
	repo  Repository
	wt    string
}

func newPatchRepo(t *testing.T, files map[string]string) *patchRepo {
	t.Helper()
	isolateGit(t)
	f := &patchRepo{t: t, dir: initRepo(t), state: t.TempDir()}
	for path, content := range files {
		f.write(path, content)
	}
	if len(files) > 0 {
		gitTest(t, f.dir, "add", "-A")
		gitTest(t, f.dir, "commit", "-m", "base")
	}
	f.s, _ = testService(t, f.state, f.dir)
	f.repo = registerTest(t, f.s, f.dir)
	f.wt = f.repo.Worktrees[0].ID
	return f
}

// reopen restarts the service on the same state directory.
func (f *patchRepo) reopen() {
	f.t.Helper()
	f.s.Close()
	f.s, _ = testService(f.t, f.state, f.dir)
}

func (f *patchRepo) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *patchRepo) git(args ...string) string {
	f.t.Helper()
	return gitTest(f.t, f.dir, args...)
}

// tree captures every file with its type, permissions and exact content, plus
// the whole index.
func (f *patchRepo) tree() map[string]string {
	f.t.Helper()
	return treeOf(f.t, f.dir)
}

func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{"<index>": gitTest(t, dir, "ls-files", "--stage")}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			out[rel] = "link " + target
			return err
		}
		data, err := os.ReadFile(path)
		out[rel] = info.Mode().Perm().String() + " " + string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, label string, got, want map[string]string) {
	t.Helper()
	keys := slices.Collect(maps.Keys(want))
	for key := range got {
		if _, ok := want[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		if got[key] != want[key] {
			t.Errorf("%s: %s = %q, want %q", label, key, got[key], want[key])
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

func (f *patchRepo) identities(area StageArea, paths ...string) []StageFileIdentity {
	f.t.Helper()
	status, err := f.s.InspectStaging(context.Background(), f.repo.ID, f.wt)
	if err != nil {
		f.t.Fatal(err)
	}
	entries := status.Unstaged
	if area == StageAreaStaged {
		entries = status.Staged
	}
	var out []StageFileIdentity
	for _, entry := range entries {
		if len(paths) == 0 || slices.Contains(paths, entry.Path) {
			out = append(out, entry.Identity)
		}
	}
	if len(paths) > 0 && len(out) != len(paths) {
		f.t.Fatalf("%s identities of %v: got %d", area, paths, len(out))
	}
	return out
}

func (f *patchRepo) previewShelf(selection ChangeSelection) PatchPreview {
	f.t.Helper()
	preview, err := f.s.PreviewShelfCreate(context.Background(), f.repo.ID, f.wt, selection)
	if err != nil {
		f.t.Fatal(err)
	}
	if len(preview.Blockers) > 0 {
		f.t.Fatalf("unexpected blockers: %+v", preview.Blockers)
	}
	return preview
}

func (f *patchRepo) request(preview PatchPreview, clientID string) PatchWriteRequest {
	return PatchWriteRequest{
		RepositoryID: f.repo.ID, WorktreeID: preview.WorktreeID, ConfirmationID: preview.ConfirmationID,
		PatchSHA256: preview.PatchSHA256, ClientRequestID: clientID, Name: "半成品",
	}
}

func (f *patchRepo) shelve(paths ...string) PatchWriteResult {
	f.t.Helper()
	preview := f.previewShelf(ChangeSelection{Identities: f.identities(StageAreaUnstaged, paths...)})
	result, err := f.s.ExecuteShelfCreate(context.Background(), f.request(preview, ""))
	if err != nil {
		f.t.Fatal(err)
	}
	if result.Outcome != PatchCompleted || result.Shelf == nil || result.Shelf.State != ShelfComplete {
		f.t.Fatalf("shelve: %+v", result)
	}
	return result
}

func (f *patchRepo) shelves() []ShelfEntry {
	f.t.Helper()
	list, err := f.s.ListShelves(context.Background(), f.repo.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return list.Entries
}

// crashAt returns a context that stops the operation at stage as if the
// process had died there.
func crashAt(stage string) context.Context {
	return failAt(stage, errSimulatedCrash)
}

func failAt(stage string, err error) context.Context {
	return context.WithValue(context.Background(), patchFaultHookKey{}, func(at string) error {
		if at == stage || strings.HasSuffix(stage, "*") && strings.HasPrefix(at, strings.TrimSuffix(stage, "*")) {
			return err
		}
		return nil
	})
}
