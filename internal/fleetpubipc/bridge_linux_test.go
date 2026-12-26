//go:build linux

package fleetpubipc

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

func bridgeTestConn(t *testing.T, fd int) *net.UnixConn {
	t.Helper()
	f := os.NewFile(uintptr(fd), "bridge-test")
	c, err := net.FileConn(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	unix, ok := c.(*net.UnixConn)
	if !ok {
		t.Fatal("not unix")
	}
	t.Cleanup(func() { _ = unix.Close() })
	return unix
}

func bridgeTestPair(t *testing.T, typ int) (*net.UnixConn, *net.UnixConn) {
	t.Helper()
	s, err := syscall.Socketpair(syscall.AF_UNIX, typ|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetsockoptInt(s[1], syscall.SOL_SOCKET, syscall.SO_PASSCRED, 1); err != nil {
		t.Fatal(err)
	}
	return bridgeTestConn(t, s[0]), bridgeTestConn(t, s[1])
}

func TestBridgeTransport(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("run in an isolated root namespace to exercise actual kernel UID0 credentials")
	}
	sender, recipient := bridgeTestPair(t, syscall.SOCK_SEQPACKET)
	worker := WorkerIdentity{Name: "fixture", UID: 1001, GID: 1001, Generation: "0123456789abcdef0123456789abcdef"}
	pair, err := New(context.Background(), worker.Generation)
	if err != nil {
		t.Fatal(err)
	}
	defer pair.Close()
	var child *os.File
	if err := pair.StartChild(func(f *os.File) error {
		fd, err := syscall.Dup(int(f.Fd()))
		if err == nil {
			child = os.NewFile(uintptr(fd), "worker-test")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	_, err = checkedControl(recipient, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	admitted := make(chan WorkerIdentity, 1)
	registered := make(chan *Lease, 1)
	exited := make(chan error, 1)
	receiver := &Receiver{}
	go func() {
		exited <- ReceiveNodeHandoffs(ctx, recipient, int32(os.Getpid()),
			func(_ context.Context, w WorkerIdentity) (NodeHandoffBinding, error) {
				admitted <- w
				return NodeHandoffBinding{Receiver: receiver, RegisterLease: func(lease *Lease) error {
					registered <- lease
					return nil
				}}, nil
			})
	}()
	if err := pair.HandoffNode(func(life context.Context, _ string, f *os.File) error {
		return SendNodeHandoff(life, sender, worker, f)
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-admitted:
		if got != worker {
			t.Fatal("identity mismatch")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("handoff did not reach node")
	}
	var lease *Lease
	select {
	case lease = <-registered:
		if lease.generation != worker.Generation {
			t.Fatal("wrong lease generation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("receiver lease not registered")
	}
	if _, err := child.Write([]byte{0}); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-exited:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("receiver failed to cancel")
	}
	select {
	case <-lease.Released():
	case <-time.After(3 * time.Second):
		t.Fatal("receiver failed to release registered lease")
	}
}

func TestBridgePinsBrokerPIDAndControlType(t *testing.T) {
	_, tcpLike := bridgeTestPair(t, syscall.SOCK_STREAM)
	if _, err := checkedControl(tcpLike, true); err == nil {
		t.Fatal("wrong socket transport accepted")
	}
	if os.Geteuid() != 0 {
		t.Skip("run in isolated root namespace for per-packet broker PID test")
	}
	_, recipient := bridgeTestPair(t, syscall.SOCK_SEQPACKET)
	sender, receiver := bridgeTestPair(t, syscall.SOCK_SEQPACKET)
	defer recipient.Close()
	raw, err := checkedControl(receiver, true)
	if err != nil {
		t.Fatal(err)
	}
	worker := WorkerIdentity{Name: "fixture", UID: 1001, GID: 1001, Generation: "0123456789abcdef0123456789abcdef"}
	p, err := New(context.Background(), worker.Generation)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.HandoffNode(func(life context.Context, _ string, f *os.File) error {
		return SendNodeHandoff(life, sender, worker, f)
	}); err != nil {
		t.Fatal(err)
	}
	if err := receiver.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, fd, err := readNodeHandoff(raw, int32(os.Getpid())+1)
	if !errors.Is(err, ErrUnavailable) || fd != nil {
		t.Fatal("wrong broker process accepted")
	}
}
