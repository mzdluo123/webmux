//go:build linux

// Package fleetbootstrap provides opt-in local supervisor plumbing only.
// It has no listener, network route, executable discovery input, or CLI.
package fleetbootstrap

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

const (
	BrokerActivationFD = 3
	BrokerControlFD    = 4
	NodeControlFD      = 3
	launcherPath       = "/run/webmux-multi/launcher.sock"
	shutdownGrace      = 3 * time.Second
)

var ErrUnavailable = errors.New("private fleet supervisor unavailable")

func makePair() (broker, node *os.File, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, ErrUnavailable
	}
	if err := syscall.SetsockoptInt(fds[1], syscall.SOL_SOCKET, syscall.SO_PASSCRED, 1); err != nil {
		_ = syscall.Close(fds[0])
		_ = syscall.Close(fds[1])
		return nil, nil, ErrUnavailable
	}
	return os.NewFile(uintptr(fds[0]), "fleet-broker-control"), os.NewFile(uintptr(fds[1]), "fleet-node-control"), nil
}

func exactRootExecutable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", ErrUnavailable
	}
	f, err := os.Stat(path)
	if err != nil || !f.Mode().IsRegular() || f.Mode().Perm()&0022 != 0 {
		return "", ErrUnavailable
	}
	owner, ok := f.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != 0 {
		return "", ErrUnavailable
	}
	// Linux pins the already-running executable inode even if its pathname
	// is replaced. Do not execute from a caller's PATH or state directory.
	return "/proc/self/exe", nil
}

func isActivation(f *os.File) bool {
	if f == nil {
		return false
	}
	raw, err := f.SyscallConn()
	if err != nil {
		return false
	}
	var valid bool
	err = raw.Control(func(fd uintptr) {
		if t, e := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_TYPE); e != nil || t != syscall.SOCK_STREAM {
			return
		}
		if v, e := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN); e != nil || v != 1 {
			return
		}
		a, e := syscall.Getsockname(int(fd))
		u, ok := a.(*syscall.SockaddrUnix)
		valid = e == nil && ok && u.Name == launcherPath
	})
	return err == nil && valid
}

// Run takes ownership of an already-activated broker socket. The only child
// image is the root-owned running executable; private role names are fixed and
// not mounted by this package. Configuration must be prevalidated, root-owned
// and non-secret in argv. The root introduction supplies only the exact child
// PID over its inherited start boundary, never through a browser or the wire.
func Run(ctx context.Context, activation *os.File, nodeUID, nodeGID uint32, brokerArgs, nodeArgs []string) error {
	if activation != nil {
		defer func() { _ = activation.Close() }()
	}
	if ctx == nil || ctx.Err() != nil || os.Getuid() != 0 || os.Geteuid() != 0 ||
		nodeUID == 0 || nodeGID == 0 || nodeUID == ^uint32(0) || nodeGID == ^uint32(0) || !isActivation(activation) {
		return ErrUnavailable
	}
	exe, err := exactRootExecutable()
	if err != nil {
		return err
	}
	bf, nf, err := makePair()
	if err != nil {
		return err
	}
	defer func() { _ = bf.Close(); _ = nf.Close() }()
	// Linux parent deaths are associated with the spawning thread. Keep the
	// same goroutine on this OS thread until both exec children are reaped.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const brokerRole = "fleet-internal-broker"
	const nodeRole = "fleet-internal-node"
	supervisor := strconv.Itoa(os.Getpid())
	args := append([]string{brokerRole, supervisor}, brokerArgs...)
	broker := exec.Command(exe, args...)
	broker.Dir = "/"
	broker.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"}
	broker.Stdout, broker.Stderr = os.Stdout, os.Stderr
	broker.ExtraFiles = []*os.File{activation, bf}
	broker.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := broker.Start(); err != nil {
		return ErrUnavailable
	}
	_ = activation.Close()
	_ = bf.Close()
	waitBroker := waitProcess(broker)
	args = append([]string{nodeRole, supervisor, strconv.Itoa(broker.Process.Pid)}, nodeArgs...)
	node := exec.Command(exe, args...)
	node.Dir = "/"
	node.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"}
	node.Stdout, node.Stderr = os.Stdout, os.Stderr
	node.ExtraFiles = []*os.File{nf}
	node.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: &syscall.Credential{
		Uid: nodeUID, Gid: nodeGID, Groups: []uint32{}, NoSetGroups: false,
	}}
	if ctx.Err() != nil || node.Start() != nil {
		_ = nf.Close()
		stopProcess(broker.Process, waitBroker)
		return ErrUnavailable
	}
	_ = nf.Close()
	waitNode := waitProcess(node)
	select {
	case <-ctx.Done():
		// Signal both before waiting, so neither can continue to use the
		// peer while the other consumes a PAM cleanup grace window.
		_ = broker.Process.Signal(syscall.SIGTERM)
		_ = node.Process.Signal(syscall.SIGTERM)
		stopProcess(node.Process, waitNode)
		stopProcess(broker.Process, waitBroker)
		return ctx.Err()
	case <-waitBroker:
		stopProcess(node.Process, waitNode)
		return ErrUnavailable
	case <-waitNode:
		stopProcess(broker.Process, waitBroker)
		return ErrUnavailable
	}
}

func waitProcess(cmd *exec.Cmd) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return done
}

func stopProcess(p *os.Process, done <-chan struct{}) {
	_ = p.Signal(syscall.SIGTERM)
	timer := time.NewTimer(shutdownGrace)
	defer timer.Stop()
	select {
	case <-done:
		return
	case <-timer.C:
		_ = p.Kill()
		<-done
	}
}

// AdoptControl consumes the fixed inherited endpoint for its child role.
// On success the socket creator is the actual still-living root parent; node
// must subsequently verify SCM_CREDENTIALS for the supplied broker PID on
// every packet using FleetPublicationRuntime.Run. Never call it in stock mode.
func AdoptControl(supervisorPID int, node bool) (*net.UnixConn, error) {
	if supervisorPID <= 1 || os.Getppid() != supervisorPID ||
		os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() ||
		(node && (os.Geteuid() == 0 || os.Getegid() == 0)) ||
		(!node && os.Geteuid() != 0) {
		return nil, ErrUnavailable
	}
	fd := BrokerControlFD
	if node {
		fd = NodeControlFD
	}
	return adoptControl(fd, supervisorPID, 0, node)
}

func adoptControl(fd, supervisorPID int, supervisorUID uint32, node bool) (*net.UnixConn, error) {
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, syscall.FD_CLOEXEC)
	if errno != 0 {
		return nil, ErrUnavailable
	}
	f := os.NewFile(uintptr(fd), "fleet-inherited-control")
	defer func() { _ = f.Close() }()
	cred, err := syscall.GetsockoptUcred(fd, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	if err != nil || cred.Uid != supervisorUID || int(cred.Pid) != supervisorPID {
		return nil, ErrUnavailable
	}
	typ, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if err != nil || typ != syscall.SOCK_SEQPACKET {
		return nil, ErrUnavailable
	}
	domain, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_DOMAIN)
	if err != nil || domain != syscall.AF_UNIX {
		return nil, ErrUnavailable
	}
	if node {
		got, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_PASSCRED)
		if err != nil || got != 1 {
			return nil, ErrUnavailable
		}
	}
	c, err := net.FileConn(f)
	if err != nil {
		return nil, ErrUnavailable
	}
	u, ok := c.(*net.UnixConn)
	if !ok || !unnamed(u.LocalAddr()) || !unnamed(u.RemoteAddr()) {
		_ = c.Close()
		return nil, ErrUnavailable
	}
	return u, nil
}

func unnamed(a net.Addr) bool {
	u, ok := a.(*net.UnixAddr)
	return ok && u.Net == "unixpacket" && (u.Name == "" || u.Name == "@")
}
