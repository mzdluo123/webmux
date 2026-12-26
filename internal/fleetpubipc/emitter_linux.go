//go:build linux

package fleetpubipc

import (
	"context"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

const emitWriteDeadline = 4 * time.Second

// Emitter is the worker-side producer of liveness evidence only. It is never
// called by terminal creation/attach or automatically mounted by stock workers.
type trackedRun struct {
	run  string
	done chan struct{}
}

type Emitter struct {
	life     context.Context
	cancel   context.CancelFunc
	conn     *net.UnixConn
	mu       sync.Mutex
	sequence uint64
	active   map[string]trackedRun
	seen     map[runKey]struct{}
}

// NewWorkerEmitter consumes the worker's already adopted FD6 (including on
// errors). generation is pinned by the supervisor's existing worker identity,
// never chosen by a local HTTP operation or an untrusted frame.
func NewWorkerEmitter(owner context.Context, adopted *os.File, generation string) (*Emitter, error) {
	if adopted == nil || adopted.Fd() != ChildFD {
		if adopted != nil {
			_ = adopted.Close()
		}
		return nil, ErrUnavailable
	}
	return newWorkerEmitter(owner, adopted, generation)
}

func newWorkerEmitter(owner context.Context, adopted *os.File, generation string) (*Emitter, error) {
	if adopted == nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = adopted.Close() }()
	if owner == nil || owner.Err() != nil || !validGeneration(generation) {
		return nil, ErrUnavailable
	}
	conn, err := net.FileConn(adopted)
	if err != nil {
		return nil, ErrUnavailable
	}
	unix, ok := conn.(*net.UnixConn)
	if !ok || unix.LocalAddr().Network() != "unix" || !unnamed(unix.LocalAddr()) || !unnamed(unix.RemoteAddr()) {
		_ = conn.Close()
		return nil, ErrUnavailable
	}
	life, cancel := context.WithCancel(owner)
	e := &Emitter{life: life, cancel: cancel, conn: unix, active: make(map[string]trackedRun), seen: make(map[runKey]struct{})}
	context.AfterFunc(life, func() { _ = unix.Close() })
	if err := e.write(Frame{Kind: Hello, Generation: generation}); err != nil {
		e.Close()
		return nil, err
	}
	go func() {
		// Node is receive-only. EOF and any unexpected traffic retire the
		// generation. The blocking kernel wait is canceled by Close/context.
		var b [1]byte
		_, _ = unix.Read(b[:])
		e.Close()
	}()
	return e, nil
}

func (e *Emitter) Close() {
	if e != nil {
		e.cancel()
		_ = e.conn.Close()
	}
}

func (e *Emitter) Done() <-chan struct{} { return e.life.Done() }

// TrackSelected requires an explicit trusted operator-side choice of an
// existing local Session. This does not inspect arbitrary JSON, launch a
// terminal, pick a grant or use coordinator/browser identity as authority.
func (e *Emitter) TrackSelected(selected *session.Session) error {
	pin, ok := selected.PinLiveFleetRun()
	if !ok {
		return ErrUnavailable
	}
	return e.track(pin.ID(), pin.Generation(), pin.Done())
}

// TrackSelectedRun refuses a replacement PTY even if a browser's previously
// displayed terminal ID still refers to the retained Session object.
func (e *Emitter) TrackSelectedRun(selected *session.Session, expectedRun string) error {
	pin, ok := selected.PinLiveFleetRun()
	if !ok || pin.Generation() != expectedRun {
		return ErrUnavailable
	}
	return e.track(pin.ID(), pin.Generation(), pin.Done())
}

// StopSelectedRun sends END for this exact selected run without ending the PTY.
// Unknown or retired bindings are not republished or confused with replacements.
func (e *Emitter) StopSelectedRun(terminal, run string) error {
	if e == nil || e.life.Err() != nil {
		return ErrUnavailable
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stopLocked(runKey{terminal, run})
}

func (e *Emitter) stopLocked(key runKey) error {
	active, ok := e.active[key.terminal]
	if !ok || active.run != key.run {
		return ErrSequence
	}
	delete(e.active, key.terminal)
	close(active.done)
	return e.next(End, key)
}

func (e *Emitter) track(terminal, run string, runDone <-chan struct{}) error {
	if e == nil || e.life.Err() != nil || runDone == nil || !validRef(terminal) || !validRef(run) {
		return ErrUnavailable
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	key := runKey{terminal, run}
	if _, exists := e.seen[key]; exists || e.active[terminal].run != "" ||
		len(e.active) >= MaxLiveRuns || len(e.seen) >= MaxDistinctRuns {
		return ErrSequence
	}
	select {
	case <-runDone:
		return ErrUnavailable
	default:
	}
	if err := e.next(Live, key); err != nil {
		return err
	}
	active := trackedRun{run: run, done: make(chan struct{})}
	e.active[terminal] = active
	e.seen[key] = struct{}{}
	go func() {
		select {
		case <-runDone:
			e.mu.Lock()
			defer e.mu.Unlock()
			_ = e.stopLocked(key)
		case <-active.done:
		case <-e.life.Done():
		}
	}()
	return nil
}

// Caller holds the mutex. A short/failed write closes the stream; no replay.
func (e *Emitter) next(kind Kind, key runKey) error {
	if e.sequence >= ^uint64(0)-1 {
		e.Close()
		return ErrSequence
	}
	f := Frame{Kind: kind, Sequence: e.sequence + 1, Terminal: key.terminal, Run: key.run}
	if err := e.write(f); err != nil {
		e.Close()
		return err
	}
	e.sequence = f.Sequence
	return nil
}

func (e *Emitter) write(f Frame) error {
	if e.life.Err() != nil {
		return ErrUnavailable
	}
	wire, err := EncodeFrame(f)
	if err != nil {
		return err
	}
	if e.conn.SetWriteDeadline(time.Now().Add(emitWriteDeadline)) != nil {
		return ErrUnavailable
	}
	n, err := e.conn.Write(wire)
	if err != nil {
		return ErrUnavailable
	}
	if n != len(wire) {
		return io.ErrShortWrite
	}
	return nil
}
