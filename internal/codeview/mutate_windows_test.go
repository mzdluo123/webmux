//go:build windows

package codeview

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

func setupWindowsCodeview(t *testing.T) (*Service, string, string) {
	t.Helper()
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	m := session.NewManager(session.Options{DefaultCwd: root})
	item, err := m.Create(session.CreateInput{
		Cwd:  root,
		Cmd:  []string{comspec, "/c", "ping -n 30 127.0.0.1 >nul"},
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	s := New(m, nil)
	t.Cleanup(func() {
		s.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		m.Shutdown(ctx)
	})
	return s, item.Info().ID, root
}

func TestWindowsCodeviewMutationsArchiveAndSecurity(t *testing.T) {
	s, id, root := setupWindowsCodeview(t)
	ctx := context.Background()

	// Seed a .git directory to verify security rejection.
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[core]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := s.Context(ctx, id, RootWorkspace)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}

	// Reject backslash, trailing dot/space .git bypasses, and reserved names.
	for _, bad := range []string{`sub\secret.txt`, `.git./config`, `.git /config`, `.git/config`} {
		if _, err := nodePath(nodeID(bad)); err == nil {
			t.Fatalf("nodePath(%q) succeeded, want error", bad)
		}
	}
	for _, badName := range []string{"CON", "NUL.txt", "COM1", "trail.", "trail ", `a\b`, "a:b", ".git"} {
		if _, err := cleanName(badName); err == nil {
			t.Fatalf("cleanName(%q) succeeded, want error", badName)
		}
	}

	// Mkdir + Upload + Commit (including non-overwriting duplicate suffix).
	mk, err := s.Mkdir(ctx, id, c.ID, "", "docs")
	if err != nil || len(mk.Nodes) != 1 || mk.Nodes[0].Path != "docs" {
		t.Fatalf("Mkdir = %+v, %v", mk, err)
	}
	uploadFile := func(parentID, filename, body string) Node {
		t.Helper()
		up, err := s.Upload(ctx, id, c.ID, parentID, filename)
		if err != nil {
			t.Fatalf("Upload(%s): %v", filename, err)
		}
		defer up.Close()
		if err := up.Write(strings.NewReader(body), 1024); err != nil {
			t.Fatalf("Upload.Write: %v", err)
		}
		mut, err := up.Commit()
		if err != nil || len(mut.Nodes) != 1 {
			t.Fatalf("Upload.Commit: %+v, %v", mut, err)
		}
		return mut.Nodes[0]
	}
	n1 := uploadFile(mk.Nodes[0].ID, "note.txt", "hello-1")
	n2 := uploadFile(mk.Nodes[0].ID, "note.txt", "hello-2")
	if n2.Name == n1.Name {
		t.Fatalf("second upload overwrote %q", n1.Name)
	}

	// Case-only Rename on Windows NTFS should update casing in place.
	rn, err := s.Rename(ctx, id, c.ID, n1.ID, "Note.txt")
	if err != nil || len(rn.Nodes) != 1 || rn.Nodes[0].Name != "Note.txt" {
		t.Fatalf("case-only Rename = %+v, %v", rn, err)
	}

	// Copy and Move without deadlock; reject case-insensitive self-copy.
	dstDir, err := s.Mkdir(ctx, id, c.ID, "", "dest")
	if err != nil {
		t.Fatalf("Mkdir dest: %v", err)
	}
	if _, err := s.Copy(ctx, id, c.ID, []string{mk.Nodes[0].ID}, nodeID("DOCS"), ModeCopy); err == nil {
		t.Fatal("expected case-insensitive self-copy to be rejected")
	}
	cp, err := s.Copy(ctx, id, c.ID, []string{rn.Nodes[0].ID}, dstDir.Nodes[0].ID, ModeCopy)
	if err != nil || len(cp.Nodes) != 1 {
		t.Fatalf("Copy = %+v, %v", cp, err)
	}
	mv, err := s.Copy(ctx, id, c.ID, []string{n2.ID}, dstDir.Nodes[0].ID, ModeMove)
	if err != nil || len(mv.Nodes) != 1 {
		t.Fatalf("Move = %+v, %v", mv, err)
	}

	// Archive produces valid ZIP excluding .git.
	arch, err := s.Archive(ctx, id, c.ID, "", true)
	if err != nil {
		t.Fatalf("Archive: %v", err)
	}
	var zipBuf bytes.Buffer
	err = arch.WriteTo(ctx, &zipBuf)
	arch.Close()
	if err != nil {
		t.Fatalf("Archive.WriteTo: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	foundNote := false
	for _, zf := range zr.File {
		if strings.Contains(strings.ToLower(zf.Name), "/.git/") {
			t.Fatalf("archive leaked .git entry: %s", zf.Name)
		}
		if strings.HasSuffix(zf.Name, "/Note.txt") {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatal("archive missing Note.txt")
	}

	// Non-recursive Delete on file succeeds without panic (H1).
	if err := s.Delete(ctx, id, c.ID, cp.Nodes[0].ID, false); err != nil {
		t.Fatalf("Delete file: %v", err)
	}
	// Non-recursive Delete on non-empty dir returns ErrConflict.
	if err := s.Delete(ctx, id, c.ID, dstDir.Nodes[0].ID, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("non-recursive Delete on non-empty dir = %v, want ErrConflict", err)
	}
	// Recursive Delete removes dir cleanly.
	if err := s.Delete(ctx, id, c.ID, dstDir.Nodes[0].ID, true); err != nil {
		t.Fatalf("recursive Delete: %v", err)
	}

	// RootFilesystem + Locate normalizes slashes on Windows.
	fsCtx, err := s.Context(ctx, id, RootFilesystem)
	if err != nil {
		t.Fatalf("Context(RootFilesystem): %v", err)
	}
	loc, err := s.Locate(ctx, id, fsCtx.ID, filepath.Join(root, "docs", "Note.txt"))
	if err != nil {
		t.Fatalf("Locate on RootFilesystem: %v", err)
	}
	if strings.Contains(loc.Path, `\`) {
		t.Fatalf("Locate path contained backslash: %q", loc.Path)
	}
}
