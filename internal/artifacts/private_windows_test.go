//go:build windows

package artifacts

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsPrivateDirHasProtectedDACL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "art")
	if err := private(dir, true); err != nil {
		t.Fatalf("private(create): %v", err)
	}
	if err := private(dir, false); err != nil {
		t.Fatalf("private(recheck): %v", err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("expected SE_DACL_PROTECTED on %s, got control=%#x", dir, control)
	}
}

func TestWindowsPrivateDirRejectsUnprotectedDACL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "inherited")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := private(dir, false); err == nil {
		t.Fatal("expected unprotected inherited directory to be rejected")
	}
}
