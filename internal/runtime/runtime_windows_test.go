//go:build windows

package runtime

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSocketPathRulesWindows(t *testing.T) {
	long := `C:\` + strings.Repeat("d", maxSocketPath)
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	tests := []struct {
		name, state string
		env         map[string]string
		wantPrefix  string
		wantErr     bool
	}{
		{"default", `C:\Users\u\webmux`, nil, `C:\Users\u\webmux\run\webmux.sock`, false},
		{"fallback localappdata", long, map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`}, `C:\Users\u\AppData\Local\webmux\`, false},
		{"fallback temp", long, map[string]string{"TEMP": `C:\Temp`}, `C:\Temp\webmux\`, false},
		{"no fallback dir", long, nil, "", true},
		{"fallback too long", long, map[string]string{"LOCALAPPDATA": long, "TEMP": long}, "", true},
	}
	for _, tt := range tests {
		got, err := SocketPath(tt.state, env(tt.env))
		if tt.wantErr != (err != nil) || !strings.HasPrefix(got, tt.wantPrefix) {
			t.Errorf("%s: got %q %v", tt.name, got, err)
		}
		if tt.name == "fallback localappdata" && len(got) != len(`C:\Users\u\AppData\Local\webmux\`)+12+len(".sock") {
			t.Errorf("fallback name %q", got)
		}
	}
	a, _ := SocketPath(long, env(map[string]string{"TEMP": `C:\T`}))
	b, _ := SocketPath(long+"x", env(map[string]string{"TEMP": `C:\T`}))
	if a == b {
		t.Fatal("fallback does not depend on the state directory")
	}
}

func TestWindowsListenSocketProtectedDACL(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "run", "webmux.sock")
	listener, err := ListenSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("expected SE_DACL_PROTECTED on %s, got control=%#x", path, control)
	}
}
