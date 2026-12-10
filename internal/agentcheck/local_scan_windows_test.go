//go:build windows

package agentcheck

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsLookPathAndBatchVersionProbe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bin dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "fakeagent.cmd")
	if err := os.WriteFile(shim, []byte("@echo off\r\necho fakeagent 2.4.1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "Path="+dir, "PATHEXT=.COM;.EXE;.BAT;.CMD")
	got := lookPathInEnv("fakeagent", env)
	if !strings.EqualFold(got, shim) {
		t.Fatalf("lookPathInEnv = %q, want %q", got, shim)
	}
	svc := New(Options{VersionTimeout: 5 * time.Second})
	ver, timedOut, aborted := svc.readBinaryVersion(context.Background(), env, got)
	if timedOut || aborted || ver != "2.4.1" {
		t.Fatalf("readBinaryVersion = (%q, timedOut=%v, aborted=%v), want (\"2.4.1\", false, false)", ver, timedOut, aborted)
	}
}
