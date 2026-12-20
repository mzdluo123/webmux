//go:build windows

package tailscale

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeWindowsCLI(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tailscale.EXE")
	text := filepath.Join(dir, "tailscale.txt")
	for _, path := range []string{exe, text} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".EXE")
	for _, cmd := range []string{"", exe} {
		for _, provider := range []string{"auto", "linux"} {
			s := New(Options{Command: cmd, Provider: provider})
			if path, err := s.locateNative(provider); err != nil || !strings.EqualFold(path, exe) {
				t.Fatalf("provider %q, command %q: path %q, err %v", provider, cmd, path, err)
			}
		}
	}
	for _, invalid := range []string{text, dir, filepath.Join(dir, "missing.exe")} {
		if _, err := New(Options{Command: invalid}).locateNative("auto"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("invalid command %q returned %v", invalid, err)
		}
	}
}
