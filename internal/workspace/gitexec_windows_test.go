//go:build windows

package workspace

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWindowsReadGitExecutionAndCancel(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := ReadGit(ctx, t.TempDir(), 4096, "--version")
	if err != nil {
		t.Fatalf("ReadGit --version: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(out)), "git version") {
		t.Fatalf("unexpected git --version output: %q", string(out))
	}
}
