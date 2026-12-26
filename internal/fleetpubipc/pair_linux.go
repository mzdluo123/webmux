//go:build linux

// Package fleetpubipc is a private capability transport foundation. The
// lifecycle caller is the broker; socket possession never grants a terminal.
package fleetpubipc

import (
	"context"
	"errors"
	"os"
	"sync"
	"syscall"
)

// ChildFD follows the existing ordinary listener, readiness pipe, and FD5
// private attach listener. The publication capability is a distinct socket.
const ChildFD = 6

var ErrUnavailable = errors.New("private publication channel unavailable")

// Pair holds the two private endpoints until the broker's bounded start and
// internal node handoff complete. No ambient Unix or TCP address exists.
type Pair struct {
	mu                    sync.Mutex
	life                  context.Context
	cancel                context.CancelFunc
	stop                  func() bool
	generation            string
	child, node           *os.File
	childTaken, nodeTaken bool
}

func New(lifetime context.Context, generation string) (*Pair, error) {
	if lifetime == nil || lifetime.Err() != nil || !validGeneration(generation) {
		return nil, ErrUnavailable
	}
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, ErrUnavailable
	}
	life, cancel := context.WithCancel(lifetime)
	p := &Pair{life: life, cancel: cancel, generation: generation,
		node:  os.NewFile(uintptr(fds[0]), "fleet-publication-node"),
		child: os.NewFile(uintptr(fds[1]), "fleet-publication-child")}
	p.mu.Lock()
	p.stop = context.AfterFunc(life, p.closeFiles)
	p.mu.Unlock()
	if life.Err() != nil {
		p.Close()
		return nil, ErrUnavailable
	}
	return p, nil
}

func validGeneration(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// StartChild borrows the CLOEXEC source descriptor for one synchronous,
// trusted exec.Cmd.Start using ExtraFiles index ChildFD-3. Never let the
// callback close the borrowed file or submit an arbitrary child process.
// Endpoint remains closed in the parent once Start returns, so actual child
// death is observable as EOF. The broker supplies exact-child lifetime.
func (p *Pair) StartChild(start func(*os.File) error) error {
	if p == nil || start == nil {
		return ErrUnavailable
	}
	p.mu.Lock()
	if p.childTaken || p.child == nil || p.life.Err() != nil {
		p.mu.Unlock()
		return ErrUnavailable
	}
	p.childTaken = true
	child := p.child
	p.child = nil
	p.mu.Unlock()
	defer func() { _ = child.Close() }()
	if err := start(child); err != nil || p.life.Err() != nil {
		p.Close()
		return ErrUnavailable
	}
	return nil
}

// HandoffNode injects only a trusted internal node consumer. The borrowed
// descriptor stays broker-owned and is closed by generation death. No callback
// is registered by a network request; cross-process SCM_RIGHTS is not supplied.
// callback should synchronously register the receiver and return promptly.
// The exact generation, not anything in a worker frame, identifies the lease.
func (p *Pair) HandoffNode(accept func(context.Context, string, *os.File) error) error {
	if p == nil || accept == nil {
		return ErrUnavailable
	}
	p.mu.Lock()
	if p.nodeTaken || p.node == nil || p.life.Err() != nil {
		p.mu.Unlock()
		return ErrUnavailable
	}
	p.nodeTaken = true
	node := p.node
	p.mu.Unlock()
	if err := accept(p.life, p.generation, node); err != nil || p.life.Err() != nil {
		p.Close()
		return ErrUnavailable
	}
	return nil
}

// Close invalidates only this generation. Shutdown wakes blocked I/O even
// if an in-process node consumer obtained a duplicate socket descriptor.
func (p *Pair) Close() {
	if p == nil {
		return
	}
	p.cancel()
	p.closeFiles()
}

func (p *Pair) closeFiles() {
	p.mu.Lock()
	child, node, stop := p.child, p.node, p.stop
	p.child, p.node, p.stop = nil, nil, nil
	p.mu.Unlock()
	if stop != nil {
		stop()
	}
	if child != nil {
		_ = child.Close()
	}
	if node != nil {
		if c, err := node.SyscallConn(); err == nil {
			_ = c.Control(func(fd uintptr) { _ = syscall.Shutdown(int(fd), syscall.SHUT_RDWR) })
		}
		_ = node.Close()
	}
}

// AdoptWorker is called at the start of the exact opt-in worker, before
// NSS/PAM commands, PTY creation, or other executable children. Never call
// it from legacy worker startup: fd6 is not reserved there.
func AdoptWorker() (*os.File, error) { return adoptWorker(ChildFD) }

func adoptWorker(fd int) (*os.File, error) {
	if fd < 3 {
		return nil, ErrUnavailable
	}
	// Go setters do not report errors; explicitly require successful fcntl.
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, syscall.FD_CLOEXEC)
	if errno != 0 {
		return nil, ErrUnavailable
	}
	reject := func() (*os.File, error) {
		_ = syscall.Close(fd)
		return nil, ErrUnavailable
	}
	d, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_DOMAIN)
	if err != nil || d != syscall.AF_UNIX {
		return reject()
	}
	t, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if err != nil || t != syscall.SOCK_STREAM {
		return reject()
	}
	listening, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN)
	if err != nil || listening != 0 {
		return reject()
	}
	if _, err := syscall.Getpeername(fd); err != nil {
		return reject()
	}
	return os.NewFile(uintptr(fd), "fleet-publication-transport"), nil
}
