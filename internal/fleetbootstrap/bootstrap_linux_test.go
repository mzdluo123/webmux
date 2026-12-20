//go:build linux

package fleetbootstrap

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestFleetBootstrapControlIsCLOEXECAndPassCred(t *testing.T) {
	b, n, err := makePair()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close(); _ = n.Close() }()
	for i, f := range []*os.File{b, n} {
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFD, 0)
		if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
			t.Fatal("inheritable source descriptor")
		}
		if pc, err := syscall.GetsockoptInt(int(f.Fd()), syscall.SOL_SOCKET, syscall.SO_PASSCRED); err != nil || pc != i {
			t.Fatal("unexpected credential mode")
		}
	}
	// Duplicate only to isolate ownership accepted by adoptControl.
	raw, _, errno := syscall.Syscall(syscall.SYS_FCNTL, n.Fd(), syscall.F_DUPFD_CLOEXEC, 10)
	if errno != 0 {
		t.Fatal(errno)
	}
	u, err := adoptControl(int(raw), os.Getpid(), uint32(os.Geteuid()), true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = u.Close() }()
	if err := u.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("fixture")); err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 32)
	oob := make([]byte, 128)
	nread, nc, _, _, err := u.ReadMsgUnix(payload, oob)
	if err != nil || string(payload[:nread]) != "fixture" {
		t.Fatalf("packet: %v", err)
	}
	msg, err := syscall.ParseSocketControlMessage(oob[:nc])
	if err != nil || len(msg) != 1 {
		t.Fatal("missing kernel credentials")
	}
	cred, err := syscall.ParseUnixCredentials(&msg[0])
	if err != nil || int(cred.Pid) != os.Getpid() || cred.Uid != uint32(os.Geteuid()) {
		t.Fatal("wrong peer identity")
	}
	_ = b.Close()
	if got, _, _, _, err := u.ReadMsgUnix(payload, oob); got != 0 || err == nil {
		t.Fatal("broker EOF did not wake reader")
	}
}

func TestFleetBootstrapUntrustedParentRejected(t *testing.T) {
	b, n, err := makePair()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close(); _ = n.Close() }()
	for _, tc := range []struct {
		pid     int
		uid     uint32
		receive bool
	}{
		{os.Getpid() + 1, uint32(os.Geteuid()), true},
		{os.Getpid(), uint32(os.Geteuid()) + 1, true},
	} {
		fd, _, errno := syscall.Syscall(syscall.SYS_FCNTL, n.Fd(), syscall.F_DUPFD_CLOEXEC, 10)
		if errno != 0 {
			t.Fatal(errno)
		}
		if conn, err := adoptControl(int(fd), tc.pid, tc.uid, tc.receive); conn != nil || err == nil {
			t.Fatal("wrong creator accepted")
		}
	}
	if err := Run(context.Background(), nil, 1001, 1001, nil, nil); err != ErrUnavailable {
		t.Fatal("stock/no activation unexpectedly ran")
	}
}
