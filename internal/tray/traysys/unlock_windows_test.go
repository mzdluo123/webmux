//go:build windows

package traysys

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestUnlockHelperProcess(t *testing.T) {
	mode := os.Getenv("WEBMUX_UNLOCK_TEST_MODE")
	if mode == "" {
		return
	}
	readyFile := os.Getenv("WEBMUX_UNLOCK_READY_FILE")
	switch mode {
	case "lock":
		target := os.Getenv("WEBMUX_UNLOCK_TARGET_FILE")
		p, err := windows.UTF16PtrFromString(target)
		if err != nil {
			os.Exit(2)
		}
		h, err := windows.CreateFile(
			p,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, // exclusive lock (FileShare.None)
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_ATTRIBUTE_NORMAL,
			0,
		)
		if err != nil {
			os.Exit(3)
		}
		defer func() { _ = windows.CloseHandle(h) }()
		_ = os.WriteFile(readyFile, []byte("locked"), 0o600)
		time.Sleep(60 * time.Second)
	case "sleep":
		_ = os.WriteFile(readyFile, []byte("running"), 0o600)
		time.Sleep(60 * time.Second)
	}
	os.Exit(0)
}

func waitReadyFlag(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			_ = os.Remove(path)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", path)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestUnlockInstallDirTerminatesRunningAndExternalLockers(t *testing.T) {
	dir := t.TempDir()
	lockedFile := filepath.Join(dir, "webmux.exe")
	if err := os.WriteFile(lockedFile, []byte("initial binary"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Copy test binary into dir as a running in-dir executable (simulates running webmux service/worker).
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	selfBytes, err := os.ReadFile(selfExe)
	if err != nil {
		t.Fatal(err)
	}
	inDirExe := filepath.Join(dir, "webmux-worker.exe")
	if err := os.WriteFile(inDirExe, selfBytes, 0o700); err != nil {
		t.Fatal(err)
	}
	inDirReady := filepath.Join(t.TempDir(), "indir.ready")
	inDirCmd := exec.Command(inDirExe, "-test.run=^TestUnlockHelperProcess$")
	inDirCmd.Env = append(os.Environ(),
		"WEBMUX_UNLOCK_TEST_MODE=sleep",
		"WEBMUX_UNLOCK_READY_FILE="+inDirReady,
	)
	if err := inDirCmd.Start(); err != nil {
		t.Fatalf("start in-dir process: %v", err)
	}
	defer func() {
		if inDirCmd.Process != nil {
			_ = inDirCmd.Process.Kill()
			_, _ = inDirCmd.Process.Wait()
		}
	}()
	waitReadyFlag(t, inDirReady)

	// 2. Spawn an external process (from outside dir) holding a FileShare.None lock on dir\webmux.exe.
	extReady := filepath.Join(t.TempDir(), "external.ready")
	extCmd := exec.Command(selfExe, "-test.run=^TestUnlockHelperProcess$")
	extCmd.Env = append(os.Environ(),
		"WEBMUX_UNLOCK_TEST_MODE=lock",
		"WEBMUX_UNLOCK_TARGET_FILE="+lockedFile,
		"WEBMUX_UNLOCK_READY_FILE="+extReady,
	)
	if err := extCmd.Start(); err != nil {
		t.Fatalf("start external locker: %v", err)
	}
	defer func() {
		if extCmd.Process != nil {
			_ = extCmd.Process.Kill()
			_, _ = extCmd.Process.Wait()
		}
	}()
	waitReadyFlag(t, extReady)

	// Confirm both files are locked before UnlockInstallDir.
	if err := os.WriteFile(lockedFile, []byte("should fail"), 0o600); err == nil {
		t.Fatal("expected exclusive lock to prevent os.WriteFile before UnlockInstallDir")
	}
	if err := os.Remove(inDirExe); err == nil {
		t.Fatal("expected running executable image to prevent os.Remove before UnlockInstallDir")
	}

	// UnlockInstallDir must terminate both the in-dir running binary and the external file locker.
	if err := UnlockInstallDir(UnlockDirOptions{Dir: dir}, nil); err != nil {
		t.Fatalf("UnlockInstallDir: %v", err)
	}

	if err := os.WriteFile(lockedFile, []byte("updated binary"), 0o600); err != nil {
		t.Fatalf("os.WriteFile after UnlockInstallDir failed: %v", err)
	}
	if err := os.WriteFile(inDirExe, []byte("overwritten worker"), 0o700); err != nil {
		t.Fatalf("overwriting in-dir executable after UnlockInstallDir failed: %v", err)
	}
}
