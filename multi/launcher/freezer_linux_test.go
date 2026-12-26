//go:build linux

package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestFreezerPath(t *testing.T) {
	got, err := freezerPath("0::/system.slice/a.service\n11:freezer:/\n")
	if err != nil || got != freezerMount {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"0::/", "1:freezer:/../outside", "1:freezer:relative", "1:other:/"} {
		if _, err := freezerPath(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestFreezerWorkerLifecycle(t *testing.T) {
	if os.Getenv("WEBMUX_TEST_FREEZER") != "1" {
		t.Skip("requires a delegated freezer hierarchy")
	}
	base, err := delegatedRoot()
	if err != nil || !legacyGroup(base) {
		t.Fatal(base, err)
	}
	path, err := os.MkdirTemp(base, "test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	group, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer group.Close()
	cmd := exec.Command("/bin/sh", "-c", "sleep 30 & wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}, Setsid: true, UseCgroupFD: true}
	if err = startWorker(cmd, path, group); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	deadline := time.Now().Add(3 * time.Second)
	for {
		data, err := os.ReadFile(filepath.Join(path, "cgroup.procs"))
		if err != nil {
			t.Fatal(err)
		}
		if len(strings.Fields(string(data))) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker membership: %q", data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err = killGroup(path); err != nil {
		t.Fatal(err)
	}
	if cmd.Wait() == nil {
		t.Fatal("expected signal exit")
	}
	if err = killGroup(path); err != nil {
		t.Fatal(err)
	}
}
