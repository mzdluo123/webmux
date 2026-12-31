package worktreefs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// diskPerm is the mode a file created with perm reports. Windows only keeps
// the read-only attribute.
func diskPerm(perm os.FileMode) os.FileMode {
	if runtime.GOOS == "windows" {
		return 0o666
	}
	return perm
}

func TestPublishReplacesOnlyTheExpectedState(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "sub", "file")
	if err := Publish(root, "sub/file", Expect{}, Entry{Perm: 0o600, Content: []byte("one")}, 64); err != nil {
		t.Fatal(err)
	}
	created, err := ReadEntry(root, "sub/file", 64)
	if err != nil || !created.Exists || created.Perm != diskPerm(0o600) || string(created.Content) != "one" {
		t.Fatalf("created: %+v %v", created, err)
	}
	if err := Publish(root, "sub/file", Expect{}, Entry{Content: []byte("two")}, 64); !errors.Is(err, ErrStale) {
		t.Fatalf("replaced an unexpected file: %v", err)
	}
	expect := Expect{Exists: true, SHA256: created.SHA256()}
	if err := Publish(root, "sub/file", expect, Entry{Executable: true, Content: []byte("two")}, 64); err != nil {
		t.Fatal(err)
	}
	if replaced, err := ReadEntry(root, "sub/file", 64); err != nil || replaced.Perm != diskPerm(0o700) || string(replaced.Content) != "two" {
		t.Fatalf("private file widened or not replaced: %+v %v", replaced, err)
	}
	if err := Publish(root, "sub/file", expect, Entry{Content: []byte("three")}, 64); !errors.Is(err, ErrStale) {
		t.Fatalf("stale digest accepted: %v", err)
	}
	if _, err := ReadEntry(root, "sub/file", 2); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size limit: %v", err)
	}
	if _, err := ReadEntry(root, "sub", 64); !errors.Is(err, ErrOccupied) {
		t.Fatalf("directory: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatalf("temporary files left: %v %v", entries, err)
	}
}

func TestPublishChangesTypeAndNeverFollowsLinks(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Publish(root, "link", Expect{}, Entry{Symlink: true, Content: []byte(victim)}, 64); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	link, err := ReadEntry(root, "link", 64)
	if err != nil || !link.Symlink || string(link.Content) != victim {
		t.Fatalf("link: %+v %v", link, err)
	}
	if err := Publish(root, "link", Expect{Exists: true, SHA256: link.SHA256()}, Entry{Content: []byte("x")}, 64); !errors.Is(err, ErrStale) {
		t.Fatalf("type mismatch accepted: %v", err)
	}
	if err := Publish(root, "link", Expect{Exists: true, Symlink: true, SHA256: link.SHA256()}, Entry{Content: []byte("x")}, 64); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := Publish(root, "dir/victim", Expect{Exists: true, SHA256: Snapshot{Exists: true, Content: []byte("keep")}.SHA256()}, Entry{Content: []byte("x")}, 64); !errors.Is(err, ErrSymlink) {
		t.Fatalf("wrote through a linked directory: %v", err)
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Fatalf("victim changed: %q", data)
	}
}
