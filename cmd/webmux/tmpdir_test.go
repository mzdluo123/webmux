package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// macOS places TMPDIR behind the /var -> /private/var symlink, while sessions
// and worktrees report canonical paths. Compare against the canonical form.
// WEBMUX_TEST_EXEC runs the test binary as the webmux executable: the value
// "argv" dispatches its real arguments, so a spawned command is exercised
// end to end; other values are a JSON-encoded argument list.
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == "ptyd" {
		os.Exit(ptydCommand(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if encoded := os.Getenv("WEBMUX_TEST_EXEC"); encoded != "" {
		args := os.Args[1:]
		if encoded != "argv" {
			args = nil
			if err := json.Unmarshal([]byte(encoded), &args); err != nil {
				panic(err)
			}
		}
		_ = os.Unsetenv("WEBMUX_TEST_EXEC")
		os.Exit(dispatch(args, os.Stdout, os.Stderr))
	}
	if os.Getenv("WEBMUX_SESSION_ID") != "" && os.Getenv("WEBMUX_TEST_CLEAN_ENV") == "" {
		// Re-exec once without WEBMUX_SESSION_ID so /proc/self/environ on
		// Linux is free of an outer WebMux session marker when ptyd verifies
		// peer credentials, while preserving WEBMUX_TEST_OUTER_SESSION=1.
		if exe, err := os.Executable(); err == nil {
			cmd := exec.Command(exe, os.Args[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			env := make([]string, 0, len(os.Environ())+2)
			for _, kv := range os.Environ() {
				if strings.HasPrefix(kv, "WEBMUX_SESSION_ID=") {
					continue
				}
				env = append(env, kv)
			}
			env = append(env, "WEBMUX_TEST_OUTER_SESSION=1", "WEBMUX_TEST_CLEAN_ENV=1")
			cmd.Env = env
			if err := cmd.Run(); err != nil {
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					os.Exit(ee.ExitCode())
				}
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	if os.Getenv("WEBMUX_SESSION_ID") != "" {
		_ = os.Setenv("WEBMUX_TEST_OUTER_SESSION", "1")
	}
	_ = os.Unsetenv("WEBMUX_SESSION_ID")
	if dir, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		_ = os.Setenv("TMPDIR", dir)
	}
	os.Exit(m.Run())
}
