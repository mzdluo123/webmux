//go:build linux

package fleetpubipc

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

const generation = "00000000000000000000000000000001"

func TestPublicationPairExactExecAndDeath(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p, err := New(ctx, generation)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var node *os.File
	var life context.Context
	if err := p.HandoffNode(func(c context.Context, gen string, f *os.File) error {
		life, node = c, f
		if gen != generation {
			return ErrUnavailable
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.HandoffNode(func(context.Context, string, *os.File) error { return nil }); err == nil {
		t.Fatal("duplicate node handoff")
	}
	dummy, err := os.Open("/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dummy.Close() }()
	cmd := exec.Command(os.Args[0], "-test.run=^TestPublicationPairExactExecAndDeath$")
	cmd.Env = append(os.Environ(), "WEBMUX_FLEET_TEST_CHILD=1")
	if os.Getenv("WEBMUX_FLEET_TEST_CHILD") == "1" {
		// In this dedicated child only, slot 6 is the publication endpoint.
		child, err := AdoptWorker()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = child.Close() }()
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, ChildFD, syscall.F_GETFD, 0)
		if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
			t.Fatal("child endpoint is inheritable")
		}
		if _, err := child.Write([]byte{'Y'}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := p.StartChild(func(f *os.File) error {
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFD, 0)
		if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
			return ErrUnavailable
		}
		cmd.ExtraFiles = []*os.File{dummy, dummy, dummy, f}
		return cmd.Start()
	}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	b := []byte{0}
	if _, err := io.ReadFull(node, b); err != nil || b[0] != 'Y' {
		t.Fatalf("exact child frame: %v", err)
	}
	if n, err := node.Read(b); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("worker EOF: n=%d, err=%v", n, err)
	}
	cancel()
	select {
	case <-life.Done():
	case <-time.After(time.Second):
		t.Fatal("generation did not cancel")
	}
	if err := p.StartChild(func(*os.File) error { return nil }); err == nil {
		t.Fatal("dead generation reused")
	}
}

func TestPublicationPairRejectsNonSocket(t *testing.T) {
	fds := []int{0, 0}
	if err := syscall.Pipe2(fds, syscall.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Close(fds[1]) }()
	if f, err := adoptWorker(fds[0]); err == nil || f != nil {
		t.Fatal("non-socket accepted")
	}
}
