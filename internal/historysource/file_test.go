package historysource

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPathIdentityRenameAndReplace(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "store.db")
	if err := os.WriteFile(first, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	info1, err := os.Lstat(first)
	if err != nil {
		t.Fatal(err)
	}
	id1 := PathIdentity(first, info1)
	if id1 == "" {
		t.Fatal("empty file identity")
	}

	renamed := filepath.Join(dir, "renamed.db")
	if err := os.Rename(first, renamed); err != nil {
		t.Fatal(err)
	}
	infoRenamed, err := os.Lstat(renamed)
	if err != nil {
		t.Fatal(err)
	}
	if idRenamed := PathIdentity(renamed, infoRenamed); idRenamed != id1 {
		t.Fatalf("rename changed identity: %q != %q", idRenamed, id1)
	}

	if err := os.WriteFile(first, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	info2, err := os.Lstat(first)
	if err != nil {
		t.Fatal(err)
	}
	if id2 := PathIdentity(first, info2); id2 == id1 {
		t.Fatalf("replacement kept same identity %q", id2)
	}
}

func TestSQLiteFileURLWindows(t *testing.T) {
	u, err := sqliteFileURL(`C:\Users\Alice Smith\a#b?c%d.db`, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := u.String(), "file:///C:/Users/Alice%20Smith/a%23b%3Fc%25d.db"; got != want {
		t.Fatalf("drive URL = %q, want %q", got, want)
	}
	ext, err := sqliteFileURL(`\\?\C:\Data\history.db`, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ext.String(), "file:///C:/Data/history.db"; got != want {
		t.Fatalf("extended URL = %q, want %q", got, want)
	}
	for _, unc := range []string{`\\server\share\a.db`, `\\?\UNC\server\share\a.db`, `\\?\Volume{1234}\a.db`} {
		if _, err := sqliteFileURL(unc, true); !errors.Is(err, ErrUnavailable) {
			t.Errorf("UNC/device path %q: got %v, want ErrUnavailable", unc, err)
		}
	}
}
