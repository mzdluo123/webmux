//go:build windows

package winnode

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsACLProtectionHelpers(t *testing.T) {
	root := t.TempDir()
	adminDir := filepath.Join(root, "admin-dir")
	if err := os.MkdirAll(adminDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ProtectAdminDir(adminDir); err != nil {
		t.Fatalf("ProtectAdminDir: %v", err)
	}
	if ok, err := HasProtectedDACL(adminDir); err != nil || !ok {
		t.Fatalf("HasProtectedDACL(adminDir) = %v, %v", ok, err)
	}

	secretFile := filepath.Join(adminDir, "node.credential")
	if err := os.WriteFile(secretFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ProtectAdminFile(secretFile); err != nil {
		t.Fatalf("ProtectAdminFile: %v", err)
	}
	if ok, err := HasProtectedDACL(secretFile); err != nil || !ok {
		t.Fatalf("HasProtectedDACL(secretFile) = %v, %v", ok, err)
	}

	workersRoot := filepath.Join(root, "workers")
	if err := os.MkdirAll(workersRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ProtectWorkerRootDir(workersRoot); err != nil {
		t.Fatalf("ProtectWorkerRootDir: %v", err)
	}
	if ok, err := HasProtectedDACL(workersRoot); err != nil || !ok {
		t.Fatalf("HasProtectedDACL(workersRoot) = %v, %v", ok, err)
	}

	curSID := currentProcessUserSID()
	if curSID == "" {
		t.Fatal("currentProcessUserSID returned empty SID")
	}
	userDir := filepath.Join(workersRoot, curSID)
	if err := os.MkdirAll(userDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ProtectUserDir(userDir, curSID); err != nil {
		t.Fatalf("ProtectUserDir: %v", err)
	}
	if ok, err := HasProtectedDACL(userDir); err != nil || !ok {
		t.Fatalf("HasProtectedDACL(userDir) = %v, %v", ok, err)
	}
}

func TestResolveSIDUserInfoAndStaleSocketCleanup(t *testing.T) {
	tok, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tok.Close() }()
	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		t.Fatalf("GetTokenUser: %v", err)
	}

	info, profileUser, err := resolveSIDUserInfo(tu.User.Sid, "", "someone@corp.example.test")
	if err != nil {
		t.Fatalf("resolveSIDUserInfo: %v", err)
	}
	if info.SID == "" || info.Username == "" || profileUser == "" {
		t.Fatalf("unexpected resolved user info: %+v profile=%q", info, profileUser)
	}

	// Verify fallback strips @domain for LoadUserProfileW when SID has no local SAM mapping.
	unmappedSID, err := windows.StringToSid("S-1-5-21-111111111-222222222-333333333-9999")
	if err != nil {
		t.Fatal(err)
	}
	fbInfo, fbProfileUser, err := resolveSIDUserInfo(unmappedSID, "", "alice@corp.example.test")
	if err != nil {
		t.Fatalf("resolveSIDUserInfo unmapped: %v", err)
	}
	if fbProfileUser != "alice" || fbInfo.Username != "alice@corp.example.test" {
		t.Fatalf("fallback profile username = %q, user = %+v", fbProfileUser, fbInfo)
	}

	// Verify removeStaleUserSockets removes only w-*.sock entries.
	userDir := t.TempDir()
	staleSock := filepath.Join(userDir, "w-deadbeef.sock")
	keepFile := filepath.Join(userDir, "keep.txt")
	if err := os.WriteFile(staleSock, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepFile, []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeStaleUserSockets(userDir)
	if _, err := os.Stat(staleSock); !os.IsNotExist(err) {
		t.Fatalf("expected stale socket removed, err=%v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("expected non-socket file kept, err=%v", err)
	}
}
