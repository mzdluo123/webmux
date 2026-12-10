//go:build windows

package procpeek

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestWindowsProcPeekSelfAndChildTree(t *testing.T) {
	self := os.Getpid()
	exe, cwd := RootProcess(self)
	if exe == "" || !strings.HasSuffix(strings.ToLower(exe), ".exe") {
		t.Fatalf("RootProcess(%d) exe = %q, want *.exe", self, exe)
	}
	if cwd == "" {
		t.Fatalf("RootProcess(%d) cwd is empty", self)
	}
	facts, ok := LookupProcess(self)
	if !ok || facts.PID != self || facts.Executable != exe || facts.Start == "" {
		t.Fatalf("LookupProcess(%d) = %+v, %v", self, facts, ok)
	}

	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	cmd := exec.Command(comspec, "/c", "ping -n 10 127.0.0.1 >nul")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	tree := ProcessTree(self)
	if !slices.Contains(tree, self) || !slices.Contains(tree, cmd.Process.Pid) {
		t.Fatalf("ProcessTree(%d) = %v, want self and child %d", self, tree, cmd.Process.Pid)
	}
	children := RunChildren(self)
	found := false
	for _, name := range children {
		if strings.EqualFold(name, "cmd.exe") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("RunChildren(%d) = %v, want cmd.exe", self, children)
	}
}
