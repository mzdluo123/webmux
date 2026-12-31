package workspace

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestChangelistsGroupPathsWithoutTouchingGit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPatchRepo(t, map[string]string{"a.txt": "a\n"})
	f.write("a.txt", "changed\n")
	before := f.tree()
	empty, err := f.s.GetChangelists(ctx, f.repo.ID, f.wt)
	if err != nil || empty.Revision != 0 || empty.Lists == nil {
		t.Fatalf("initial: %+v %v", empty, err)
	}
	saved, err := f.s.UpdateChangelists(ctx, f.repo.ID, f.wt, 0, []Changelist{
		{Name: " 登录 ", Paths: []string{"z.txt", "a.txt"}}, {Name: "清理", Paths: []string{}},
	})
	if err != nil || saved.Revision != 1 || saved.Lists[0].Name != "登录" || saved.Lists[0].ID == "" || saved.Lists[0].Paths[0] != "a.txt" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	sameTree(t, "grouping", f.tree(), before)

	// The second client still holds revision 0.
	if _, err := f.s.UpdateChangelists(ctx, f.repo.ID, f.wt, 0, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("stale write: %v", err)
	}
	for name, lists := range map[string][]Changelist{
		"path in two lists": {{Name: "a", Paths: []string{"x"}}, {Name: "b", Paths: []string{"x"}}},
		"same name":         {{Name: "a"}, {Name: "a"}},
		"blank name":        {{Name: "  "}},
		"long name":         {{Name: strings.Repeat("长", maxChangelistNameRunes+1)}},
		"escaping path":     {{Name: "a", Paths: []string{"../x"}}},
		"too many lists":    make([]Changelist, MaxChangelists+1),
	} {
		if _, err := f.s.UpdateChangelists(ctx, f.repo.ID, f.wt, 1, lists); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	f.reopen()
	loaded, err := f.s.GetChangelists(ctx, f.repo.ID, f.wt)
	if err != nil || loaded.Revision != 1 || len(loaded.Lists) != 2 {
		t.Fatalf("after restart: %+v %v", loaded, err)
	}
	// Deleting every list keeps the revision, so an old client stays stale.
	cleared, err := f.s.UpdateChangelists(ctx, f.repo.ID, f.wt, 1, nil)
	if err != nil || cleared.Revision != 2 || len(cleared.Lists) != 0 {
		t.Fatalf("cleared: %+v %v", cleared, err)
	}

	if err := f.s.Unregister(f.repo.ID); err != nil {
		t.Fatal(err)
	}
	if sets, err := f.s.changelistSets(); err != nil || len(sets) != 0 {
		t.Fatalf("unregistered repository kept %v %v", sets, err)
	}
}

// Shelf entries belong to the repository on disk, not to its registration.
func TestShelfEntriesSurviveUnregistering(t *testing.T) {
	t.Parallel()
	f := newPatchRepo(t, map[string]string{"a.txt": "a\n"})
	f.write("a.txt", "changed\n")
	entry := f.shelve().Shelf
	if err := f.s.Unregister(f.repo.ID); err != nil {
		t.Fatal(err)
	}
	f.repo = registerTest(t, f.s, f.dir)
	if entries := f.shelves(); len(entries) != 1 || entries[0].ID != entry.ID {
		t.Fatalf("entries: %+v", entries)
	}
}
