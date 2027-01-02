package pathutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Git detects edits made in the second an index was written by comparing file
// times with the time of the index, also in a copy on another filesystem.
func TestSnapshotKeepsModificationTime(t *testing.T) {
	t.Parallel()
	written := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, parent := range []string{t.TempDir(), "/dev/shm"} {
		if info, err := os.Stat(parent); err != nil || !info.IsDir() {
			continue
		}
		source, err := MakeTemporaryDirectory(parent, "webmux-source-")
		if err != nil {
			continue
		}
		t.Cleanup(func() { _ = source.Remove() })
		target, err := MakeTemporaryDirectory(t.TempDir(), "target-")
		if err != nil {
			t.Fatal(err)
		}
		index := filepath.Join(source.Path(), "index")
		if err := os.WriteFile(index, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(index, written, written); err != nil {
			t.Fatal(err)
		}
		snapshot, err := target.Snapshot(index)
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(snapshot); err != nil || !info.ModTime().Equal(written) {
			t.Fatalf("snapshot of %s: %v %v", index, info, err)
		}
	}
}

func TestTemporaryDirectoryRefusesReplacedRoot(t *testing.T) {
	t.Parallel()
	parent, foreign := t.TempDir(), t.TempDir()
	handle, err := MakeTemporaryDirectory(parent, "owned-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "preserved"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	moved := handle.Path() + "-moved"
	if err := os.Rename(handle.Path(), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, handle.Path()); err != nil {
		t.Fatal(err)
	}
	if err := handle.Remove(); !errors.Is(err, ErrTemporaryDirectoryUnowned) {
		t.Fatal("cleanup accepted a replacement root")
	}
	if _, err := os.Stat(filepath.Join(foreign, "preserved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(handle.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, handle.Path()); err != nil {
		t.Fatal(err)
	}
	if err := handle.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := handle.Remove(); err != nil {
		t.Fatalf("repeated cleanup: %v", err)
	}
}
