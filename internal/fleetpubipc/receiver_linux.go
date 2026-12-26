//go:build linux

package fleetpubipc

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

const (
	MaxLiveRuns = 128
	// Remember retired pairs for this finite lease. On exhaustion fail closed;
	// don't forget state and silently admit a replay of a retired run.
	MaxDistinctRuns = 4096
	frameDeadline   = 5 * time.Second
)

// Receiver is owned by one trusted broker worker slot, not a user-selected
// value or public API. Only the existing verified FD6 handoff may call Start.
type Receiver struct {
	mu          sync.Mutex
	epoch       uint64
	active      *Lease
	generations map[string]struct{}
}
type runKey struct{ terminal, run string }

// Evidence is bound to this worker generation and receiver-local epoch.
// Context ends on exact END, protocol failure, EOF, or owner revocation.
type Evidence struct {
	Terminal, Run, Generation string
	Epoch                     uint64
	Context                   context.Context
	stop                      context.CancelFunc
}

type Lease struct {
	generation string
	epoch      uint64
	life       context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	sequence   uint64
	hello      bool
	live       map[string]Evidence
	seen       map[runKey]struct{}
	wake       chan struct{}
	released   chan struct{}
}

// Start takes no ownership of the broker's original file. It duplicates only
// the already-authenticated socket, and never accepts ambient connections.
// Closing or retiring an older lease cannot affect later generations.
func (r *Receiver) Start(owner context.Context, generation string, file *os.File) (*Lease, error) {
	if r == nil || owner == nil || owner.Err() != nil || file == nil || !validGeneration(generation) {
		return nil, ErrUnavailable
	}
	conn, err := net.FileConn(file)
	if err != nil {
		return nil, ErrUnavailable
	}
	unix, ok := conn.(*net.UnixConn)
	if !ok || unix.LocalAddr().Network() != "unix" || !unnamed(unix.LocalAddr()) || !unnamed(unix.RemoteAddr()) {
		_ = conn.Close()
		return nil, ErrUnavailable
	}
	r.mu.Lock()
	_, used := r.generations[generation]
	if r.active != nil || used || len(r.generations) >= MaxDistinctRuns || r.epoch == ^uint64(0) || owner.Err() != nil {
		r.mu.Unlock()
		_ = conn.Close()
		return nil, ErrUnavailable
	}
	if r.generations == nil {
		r.generations = make(map[string]struct{})
	}
	r.generations[generation] = struct{}{}
	r.epoch++
	life, cancel := context.WithCancel(owner)
	lease := &Lease{generation: generation, epoch: r.epoch, life: life, cancel: cancel, live: make(map[string]Evidence), seen: make(map[runKey]struct{}), wake: make(chan struct{}, 1), released: make(chan struct{})}
	r.active = lease
	r.mu.Unlock()
	go func() {
		shutdown := func() {
			_ = unix.CloseRead()
			_ = unix.CloseWrite()
			_ = unix.Close()
		}
		defer func() {
			lease.cancel()
			shutdown()
			lease.mu.Lock()
			lease.live, lease.seen = nil, nil
			lease.mu.Unlock()
			r.mu.Lock()
			if r.active == lease {
				r.active = nil
			}
			r.mu.Unlock()
			close(lease.released)
		}()
		stop := context.AfterFunc(life, shutdown)
		defer stop()
		if unix.SetReadDeadline(time.Now().Add(frameDeadline)) != nil {
			return
		}
		f, err := ReadFrame(unix)
		if err != nil || lease.apply(f) != nil {
			return
		}
		for life.Err() == nil {
			// Idle between records waits for kernel EOF or owner cancellation. Once
			// the first byte arrives, its remaining bytes always have a deadline.
			if unix.SetReadDeadline(time.Time{}) != nil {
				return
			}
			var first [1]byte
			if _, err = io.ReadFull(unix, first[:]); err != nil {
				return
			}
			if unix.SetReadDeadline(time.Now().Add(frameDeadline)) != nil {
				return
			}
			f, err = ReadFrame(io.MultiReader(bytes.NewReader(first[:]), unix))
			if err != nil || lease.apply(f) != nil {
				return
			}
		}
	}()
	return lease, nil
}

func unnamed(addr net.Addr) bool {
	return addr != nil && (addr.String() == "" || addr.String() == "@")
}

func (l *Lease) Close()                { l.cancel() }
func (l *Lease) Done() <-chan struct{} { return l.life.Done() }

// Released closes after the retired lease releases the receiver slot.
func (l *Lease) Released() <-chan struct{} { return l.released }
func (l *Lease) Generation() string        { return l.generation }
func (l *Lease) Changes() <-chan struct{}  { return l.wake }

// Snapshot is only liveness state, never authorization to open a terminal.
func (l *Lease) Snapshot() []Evidence {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.life.Err() != nil {
		return nil
	}
	out := make([]Evidence, 0, len(l.live))
	for _, e := range l.live {
		out = append(out, e)
	}
	return out
}
func (l *Lease) apply(f Frame) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.life.Err() != nil || !f.valid() {
		return ErrSequence
	}
	if !l.hello {
		if f.Kind != Hello || f.Generation != l.generation {
			return ErrSequence
		}
		l.hello = true
		return nil
	}
	if f.Kind == Hello || f.Sequence != l.sequence+1 {
		return ErrSequence
	}
	key := runKey{f.Terminal, f.Run}
	switch f.Kind {
	case Live:
		if _, ok := l.live[f.Terminal]; ok {
			return ErrSequence
		}
		if _, ok := l.seen[key]; ok || len(l.live) >= MaxLiveRuns || len(l.seen) >= MaxDistinctRuns {
			return ErrSequence
		}
		life, stop := context.WithCancel(l.life)
		l.live[f.Terminal] = Evidence{Terminal: f.Terminal, Run: f.Run, Generation: l.generation, Epoch: l.epoch, Context: life, stop: stop}
		l.seen[key] = struct{}{}
	case End:
		e, ok := l.live[f.Terminal]
		if !ok || e.Run != f.Run {
			return ErrSequence
		}
		e.stop()
		delete(l.live, f.Terminal)
	default:
		return ErrSequence
	}
	l.sequence = f.Sequence
	select {
	case l.wake <- struct{}{}:
	default:
	}
	return nil
}
