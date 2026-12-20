//go:build linux

package command

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestHelpIsSideEffectFree(t *testing.T) {
	for _, name := range []string{"-h", "--help"} {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := Run([]string{name, "-config", "/this/test/must/not/open"}, &out, &errOut); code != 0 {
				t.Fatalf("help exit = %d", code)
			}
			if !strings.Contains(out.String(), "webmux multi-gateway") || errOut.Len() != 0 {
				t.Fatalf("help output = %q, stderr = %q", out.String(), errOut.String())
			}
		})
	}
}

func TestUnexpectedPositionalArgumentDoesNotStart(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"unexpected"}, &out, &errOut); code != 2 {
		t.Fatalf("invalid invocation exit = %d", code)
	}
	if !strings.Contains(errOut.String(), "unexpected arguments") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunRejectsRootBeforeOpeningConfig(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("run in isolated root test environment to exercise rejection")
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"-config", "/this/test/must/not/open"}, &out, &errOut); code != 1 {
		t.Fatalf("root gateway exit = %d", code)
	}
	if !strings.Contains(errOut.String(), "must not run as root") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}
