package artifacts

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteHandoffImageLifecycleAndIdempotency(t *testing.T) {
	m := newManager(t)
	s := New(Options{TempDir: t.TempDir(), StateDir: t.TempDir(), Manager: m})
	s.Start(func(string) bool { return false })
	t.Cleanup(s.Close)

	id := create(t, m)
	payload := []byte("fake-png-content-12345")

	path, err := s.WriteHandoffImage(id, "page-01-abcdef123456.png", payload)
	if err != nil {
		t.Fatalf("WriteHandoffImage: %v", err)
	}
	if filepath.Base(filepath.Dir(path)) != HandoffDir {
		t.Fatalf("expected parent %q, got %q", HandoffDir, path)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("read back: err=%v bytes=%q", err, got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("file mode %o is not private", info.Mode().Perm())
		}
	}

	// Idempotent rewrite with identical bytes succeeds.
	again, err := s.WriteHandoffImage(id, "page-01-abcdef123456.png", payload)
	if err != nil || again != path {
		t.Fatalf("idempotent rewrite: path=%q err=%v", again, err)
	}
	// Conflicting rewrite with different bytes fails.
	if _, err := s.WriteHandoffImage(id, "page-01-abcdef123456.png", []byte("different")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("conflicting rewrite: got %v, want ErrInvalid", err)
	}
	// Invalid names and empty payload fail.
	for _, badName := range []string{"", "../escape.png", ".hidden.png", "sub/page.png"} {
		if _, err := s.WriteHandoffImage(id, badName, payload); !errors.Is(err, ErrInvalid) {
			t.Fatalf("bad name %q: got %v, want ErrInvalid", badName, err)
		}
	}
	if _, err := s.WriteHandoffImage(id, "empty.png", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty payload: got %v, want ErrInvalid", err)
	}

	// Removing the session cleans up its artifacts folder, including handoff images.
	remove(t, m, id)
	eventually(t, "handoff image removed", func() bool {
		_, err := os.Stat(path)
		return errors.Is(err, os.ErrNotExist)
	})
}
