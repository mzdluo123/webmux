//go:build linux

package fleetlocal

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPairPathPinsTheSameGeneration(t *testing.T) {
	gen := "0123456789abcdef0123456789abcdef"
	valid := OrdinaryDir + "/19876-" + gen + ".sock"
	want := WorkerDir + "/19876-" + gen + ".sock"
	if got, err := PairPath(valid, 19876); err != nil || got != want {
		t.Fatalf("PairPath(%q) = %q, %v", valid, got, err)
	}
	for _, input := range []struct {
		path string
		uid  uint32
	}{
		{valid, 0}, {valid, 19877}, {valid, ^uint32(0)},
		{OrdinaryDir + "/019876-" + gen + ".sock", 19876},
		{OrdinaryDir + "/19876-" + strings.ToUpper(gen) + ".sock", 19876},
		{OrdinaryDir + "/19876-" + gen[:31] + ".sock", 19876},
		{OrdinaryDir + "/19876-" + gen + ".sock/../another.sock", 19876},
		{WorkerDir + "/19876-" + gen + ".sock", 19876},
	} {
		if _, err := PairPath(input.path, input.uid); err == nil {
			t.Fatalf("unexpected binding success for %q with UID %d", input.path, input.uid)
		}
	}
}

func TestProtectExactListeningDescriptor(t *testing.T) {
	p := filepath.Join(t.TempDir(), "node.sock")
	u, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = u.Close() })
	f, err := u.File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	fd := int(f.Fd())
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	if err = ProtectListener(fd, p); err != nil {
		t.Fatal(err)
	}
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
		t.Fatal("descriptor is inheritable")
	}
	if ProtectListener(fd, p+".other") == nil {
		t.Fatal("mismatched socket accepted")
	}
	tcp, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tcp.Close() })
	tf, err := tcp.File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tf.Close() })
	if ProtectListener(int(tf.Fd()), p) == nil {
		t.Fatal("TCP accepted")
	}
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rd.Close(); _ = wr.Close() })
	if ProtectListener(int(rd.Fd()), p) == nil || ProtectListener(-1, p) == nil {
		t.Fatal("pipe/missing descriptor accepted")
	}
}
