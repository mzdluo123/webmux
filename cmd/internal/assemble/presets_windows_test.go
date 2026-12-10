//go:build windows

package assemble

import (
	"slices"
	"strings"
	"testing"
)

func TestDefaultShellCmdWindows(t *testing.T) {
	for _, shell := range []string{"", "/usr/bin/bash"} {
		cmd := DefaultShellCmd(shell)
		if len(cmd) != 1 || cmd[0] == "" {
			t.Fatalf("DefaultShellCmd(%q) = %q, want single Windows shell path", shell, cmd)
		}
		lower := strings.ToLower(cmd[0])
		if !strings.HasSuffix(lower, "pwsh.exe") && !strings.HasSuffix(lower, "powershell.exe") && !strings.HasSuffix(lower, "cmd.exe") {
			t.Fatalf("DefaultShellCmd(%q) = %q, unexpected Windows default shell", shell, cmd[0])
		}
	}
	if got := DefaultShellCmd(`C:\Windows\System32\cmd.exe`); !slices.Equal(got, []string{`C:\Windows\System32\cmd.exe`}) {
		t.Fatalf("explicit Windows shell = %q", got)
	}
	if got := DefaultShellCmd(`C:\Program Files\Git\bin\BASH.EXE`); !slices.Equal(got, []string{`C:\Program Files\Git\bin\BASH.EXE`, "-l", "-i"}) {
		t.Fatalf("uppercase BASH.EXE = %q", got)
	}
	for _, shell := range []string{"", "/usr/bin/bash"} {
		presets := LaunchPresets(shell)
		if len(presets) < 2 {
			t.Fatalf("expected Shell plus agent presets, got %d", len(presets))
		}
		for _, p := range presets[1:] {
			if len(p.Cmd) > 0 && p.Cmd[0] == "/usr/bin/env" {
				t.Fatalf("preset %q unexpectedly wrapped with /usr/bin/env on Windows (SHELL=%q): %q", p.Name, shell, p.Cmd)
			}
		}
	}
}
