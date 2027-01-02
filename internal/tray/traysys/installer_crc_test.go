package traysys

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStampAndVerifyInstallerCRC(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "setup.exe")

	payload := bytes.Repeat([]byte("WebMuxSetupPayload-0123456789abcdef"), 256)
	if err := os.WriteFile(exe, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	// Unstamped file fails closed.
	if _, err := VerifyInstallerCRC(exe); !errors.Is(err, ErrMissingCRCTrailer) {
		t.Fatalf("unstamped error = %v, want ErrMissingCRCTrailer", err)
	}

	sum1, err := StampInstallerCRC(exe)
	if err != nil {
		t.Fatalf("StampInstallerCRC: %v", err)
	}
	// Re-stamping is idempotent.
	sum2, err := StampInstallerCRC(exe)
	if err != nil || sum1 != sum2 {
		t.Fatalf("re-stamp sum=%08x/%08x err=%v", sum1, sum2, err)
	}
	st, err := os.Stat(exe)
	if err != nil || st.Size() != int64(len(payload))+installerCRCTrailerSize {
		t.Fatalf("stamped size = %d, want %d", st.Size(), len(payload)+installerCRCTrailerSize)
	}

	got, err := VerifyInstallerCRC(exe)
	if err != nil || got != sum1 {
		t.Fatalf("VerifyInstallerCRC = %08x, %v, want %08x", got, err, sum1)
	}
	if code := VerifyCRCCommand([]string{exe}); code != 0 {
		t.Fatalf("VerifyCRCCommand valid = %d, want 0", code)
	}

	// Flip 1 bit inside the payload body (after offset 512) and verify mismatch is caught.
	corrupted, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	corrupted[1024] ^= 0x01
	if err := os.WriteFile(exe, corrupted, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyInstallerCRC(exe); !errors.Is(err, ErrInstallerCorrupted) {
		t.Fatalf("corrupted error = %v, want ErrInstallerCorrupted", err)
	}
	if code := VerifyCRCCommand([]string{exe}); code != 1 {
		t.Fatalf("VerifyCRCCommand corrupted = %d, want 1", code)
	}
}
