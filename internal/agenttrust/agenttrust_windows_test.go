//go:build windows

package agenttrust

import (
	"testing"

	"github.com/rainchan/webmux/internal/agentprofile/trustconfig"
)

func TestWindowsRecogniseAndTrustableCaseInsensitive(t *testing.T) {
	tr := New(trustconfig.Policy{
		Name:  "claude",
		Match: func(base string) bool { return base == "claude" },
	})
	for _, argv := range [][]string{
		{`C:\Program Files\Claude Code\CLAUDE.EXE`},
		{`"C:\Program Files\npm\claude.cmd"`, "--version"},
	} {
		p, ok := tr.recognise(argv)
		if !ok || p.Name != "claude" {
			t.Fatalf("recognise(%q) = (%q, %v), want claude", argv, p.Name, ok)
		}
	}
}
