package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// Supply an isolated checkout with web/node_modules and TMPDIR on the same
// volume. On a dedicated volume the free-block delta includes file metadata.
func TestCowPreparedProject(t *testing.T) {
	root := os.Getenv("WEBMUX_COW_BENCH_REPO")
	if root == "" {
		t.Skip("requires an isolated, prepared WebMux checkout")
	}
	s, _ := testService(t, t.TempDir(), root)
	repo := registerTest(t, s, root)
	oid := gitTest(t, root, "rev-parse", "HEAD")
	run := func(t *testing.T, dir string, args ...string) {
		cmd := exec.CommandContext(t.Context(), "pnpm", args...)
		cmd.Dir = dir
		if home := os.Getenv("WEBMUX_COW_BENCH_HOME"); home != "" {
			cmd.Env = append(os.Environ(), "HOME="+home)
		}
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := session.RunCommand(cmd); err != nil {
			t.Fatal(err)
		}
	}
	free := func(dir string) uint64 {
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			t.Fatal(err)
		}
		return uint64(st.Bfree) * uint64(st.Bsize)
	}
	for _, backend := range []string{"cow", "native"} {
		t.Run(backend, func(t *testing.T) {
			enabled := backend == "cow"
			s.UseClonePreference(func() bool { return enabled })
			parent := t.TempDir()
			before := free(parent)
			suffix, err := randomID()
			if err != nil {
				t.Fatal(err)
			}
			branch := "bench-" + backend + "-" + suffix
			start := time.Now()
			tree, err := s.CreateWorktree(context.Background(), repo.ID, CreateRequest{Path: filepath.Join(parent, "tree"), Mode: "new", Branch: branch, Base: oid})
			if err != nil || tree.CopyOnWrite != enabled {
				t.Fatalf("backend=%v error=%v", tree.CopyOnWrite, err)
			}
			creation := time.Since(start)
			if !enabled {
				t.Cleanup(func() {
					gitTest(t, root, "worktree", "remove", "--force", "--", tree.Path)
					gitTest(t, root, "branch", "-d", "--", branch)
				})
				args := []string{"--dir", "web", "install", "--frozen-lockfile"}
				if os.Getenv("WEBMUX_COW_BENCH_HOME") != "" {
					args = append(args, "--offline")
				}
				run(t, tree.Path, args...)
			}
			run(t, tree.Path, "--dir", "web", "exec", "tsc", "--version")
			elapsed := time.Since(start)
			syscall.Sync()
			after := free(parent)
			t.Logf("creation=%s first command=%s volume allocation delta=%d bytes", creation, elapsed, int64(before)-int64(after))
		})
	}
}
