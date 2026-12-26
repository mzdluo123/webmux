package multiregistry

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"
)

// This helper is compiled only for tests. Its backend is fixed to a locally
// allocated loopback address and the listener never accepts off-host traffic.
type faultMode uint8

const (
	faultForward faultMode = iota
	faultBlackhole
	faultDropToBackend
	faultDropToClient
	faultReject
)

const maxFaultLinks = 32

type faultDirection uint8

const (
	toBackend faultDirection = iota
	toClient
)

type faultLink struct {
	client, backend net.Conn
	poisoned        [2]bool // protected by localFaultProxy.mu; a dropped stream cannot heal
	once            sync.Once
}

func (l *faultLink) close() {
	l.once.Do(func() { _ = l.client.Close(); _ = l.backend.Close() })
}

type faultObservation struct {
	Accepted, Paired, Rejected, Closed, DroppedToBackend, DroppedToClient int
}

type localFaultProxy struct {
	listener net.Listener
	backend  netip.AddrPort
	mu       sync.RWMutex
	mode     faultMode
	closed   bool
	links    map[*faultLink]struct{}
	wg       sync.WaitGroup
	stopped  chan struct{} // closes after the sole Add-capable accept loop exits
	once     sync.Once
	eventsMu sync.Mutex
	observed faultObservation
	events   chan struct{}
}

func newLocalFaultProxy(t testing.TB, backend netip.AddrPort) *localFaultProxy {
	t.Helper()
	p, err := startLocalFaultProxy(backend)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func startLocalFaultProxy(backend netip.AddrPort) (*localFaultProxy, error) {
	if !backend.IsValid() || !backend.Addr().Unmap().IsLoopback() || backend.Port() == 0 || backend.Addr().Zone() != "" {
		return nil, errors.New("fault fixture backend must be concrete loopback")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &localFaultProxy{listener: listener, backend: backend, links: make(map[*faultLink]struct{}), stopped: make(chan struct{}), events: make(chan struct{})}
	go p.accept()
	return p, nil
}

func (p *localFaultProxy) Addr() string { return p.listener.Addr().String() }

func (p *localFaultProxy) Observe() faultObservation {
	p.eventsMu.Lock()
	defer p.eventsMu.Unlock()
	return p.observed
}

// Await receives connection/drop observations; no busy waits or sleeps.
func (p *localFaultProxy) Await(ctx context.Context, predicate func(faultObservation) bool) error {
	for {
		p.eventsMu.Lock()
		state, events := p.observed, p.events
		p.eventsMu.Unlock()
		if predicate(state) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-events:
		}
	}
}

func (p *localFaultProxy) note(f func(*faultObservation)) {
	p.eventsMu.Lock()
	defer p.eventsMu.Unlock()
	f(&p.observed)
	close(p.events)
	p.events = make(chan struct{})
}

func applies(m faultMode, d faultDirection) bool {
	return m == faultBlackhole || (m == faultDropToBackend && d == toBackend) || (m == faultDropToClient && d == toClient)
}

// Set applies to both active and subsequent sockets. Once bytes may have
// been discarded, that existing direction remains poisoned: restoring Forward
// only heals NEW connects. Reject closes current sockets and rejects new ones.
func (p *localFaultProxy) Set(m faultMode) {
	p.mu.Lock()
	p.mode = m
	if !p.closed {
		for l := range p.links {
			if m == faultReject {
				l.close()
				continue
			}
			for d := toBackend; d <= toClient; d++ {
				if applies(m, d) {
					l.poisoned[d] = true
				}
			}
		}
	}
	p.mu.Unlock()
}

func (p *localFaultProxy) accept() {
	defer close(p.stopped)
	dialer := net.Dialer{Timeout: 300 * time.Millisecond}
	for {
		client, err := p.listener.Accept()
		if err != nil {
			return
		}
		p.note(func(o *faultObservation) { o.Accepted++ })
		p.mu.RLock()
		reject := p.closed || p.mode == faultReject || len(p.links) >= maxFaultLinks
		p.mu.RUnlock()
		if reject {
			_ = client.Close()
			p.note(func(o *faultObservation) { o.Rejected++ })
			continue
		}
		backend, err := dialer.Dial("tcp", p.backend.String())
		if err != nil {
			_ = client.Close()
			p.note(func(o *faultObservation) { o.Rejected++ })
			continue
		}
		l := &faultLink{client: client, backend: backend}
		p.mu.Lock()
		if p.closed || p.mode == faultReject {
			p.mu.Unlock()
			l.close()
			p.note(func(o *faultObservation) { o.Rejected++ })
			continue
		}
		for d := toBackend; d <= toClient; d++ {
			l.poisoned[d] = applies(p.mode, d)
		}
		p.links[l] = struct{}{}
		p.mu.Unlock()
		p.note(func(o *faultObservation) { o.Paired++ })
		p.wg.Add(1)
		go p.run(l)
	}
}

func (p *localFaultProxy) run(l *faultLink) {
	defer p.wg.Done()
	var pumps sync.WaitGroup
	pumps.Add(2)
	go func() { defer pumps.Done(); p.pump(l, toBackend, l.client, l.backend) }()
	go func() { defer pumps.Done(); p.pump(l, toClient, l.backend, l.client) }()
	pumps.Wait()
	l.close()
	p.mu.Lock()
	delete(p.links, l)
	p.mu.Unlock()
	p.note(func(o *faultObservation) { o.Closed++ })
}

func (p *localFaultProxy) pump(l *faultLink, d faultDirection, src, dst net.Conn) {
	var b [16 << 10]byte
	for {
		n, err := src.Read(b[:])
		p.mu.RLock()
		blackholed := l.poisoned[d] || l.poisoned[1-d]
		drop := l.poisoned[d]
		if n > 0 && !drop {
			// Order each bound write against Set using the read lock; otherwise
			// already buffered payload could cross a test's blackhole barrier.
			_ = dst.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
			written, writeErr := dst.Write(b[:n])
			if writeErr != nil {
				err = writeErr
			} else if written != n {
				err = io.ErrShortWrite
			}
		}
		p.mu.RUnlock()
		if n > 0 && drop {
			p.note(func(o *faultObservation) {
				if d == toBackend {
					o.DroppedToBackend += n
				} else {
					o.DroppedToClient += n
				}
			})
		}
		if err != nil {
			if !blackholed {
				l.close()
			} // ordinary disconnect still propagates
			return // silent fault does not transmit a FIN
		}
	}
}

func (p *localFaultProxy) Close() {
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		_ = p.listener.Close()
		for l := range p.links {
			l.close()
		}
		p.mu.Unlock()
		<-p.stopped
		p.wg.Wait()
	})
}
