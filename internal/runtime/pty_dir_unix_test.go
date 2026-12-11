//go:build linux || darwin

package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPTYDirPrimaryAndFallback(t *testing.T) {
	short := "/tmp/wm"
	got, err := PTYDir(short, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(short, "run", "pty") {
		t.Fatalf("primary = %q", got)
	}
	sock, pid := PTYSocketPath(got, "abcd2345")
	if sock != filepath.Join(got, "abcd2345.sock") || pid != filepath.Join(got, "abcd2345.pid") {
		t.Fatalf("paths = %q %q", sock, pid)
	}

	longState := "/" + strings.Repeat("a/", 55) + "state"
	xdg := "/run/user/1000"
	got, err = PTYDir(longState, func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return xdg
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, filepath.Join(xdg, "webmux")) || len(got)+1+maxPTYFileName > maxSocketPath {
		t.Fatalf("xdg fallback = %q", got)
	}

	// Fallback when XDG_RUNTIME_DIR is unset (e.g. macOS or minimal container).
	got, err = PTYDir(longState, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "/tmp/webmux-") || len(got)+1+maxPTYFileName > maxSocketPath {
		t.Fatalf("tmp fallback = %q", got)
	}
}
