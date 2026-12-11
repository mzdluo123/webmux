package forward

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
)

const maxProbeConcurrency = 8

// Probe checks every forwarded port once and signals subscribers when any
// status changed. It holds no lock while dialling.
func (s *Service) Probe(ctx context.Context) {
	s.mu.Lock()
	ports := make([]int, 0, len(s.entries))
	for port := range s.entries {
		ports = append(ports, port)
	}
	s.mu.Unlock()
	if len(ports) == 0 {
		return
	}
	results := make([]Status, len(ports))
	if len(ports) == 1 {
		results[0] = StatusUnreachable
		if s.reachable(ctx, ports[0]) {
			results[0] = StatusListening
		}
	} else {
		sem := make(chan struct{}, min(len(ports), maxProbeConcurrency))
		var wg sync.WaitGroup
		for i, port := range ports {
			sem <- struct{}{}
			wg.Add(1)
			go func(idx, p int) {
				defer func() {
					<-sem
					wg.Done()
				}()
				status := StatusUnreachable
				if s.reachable(ctx, p) {
					status = StatusListening
				}
				results[idx] = status
			}(i, port)
		}
		wg.Wait()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i, port := range ports {
		status := results[i]
		// A port removed, or removed and added again, while probing keeps
		// the status its current entry already has.
		if e, ok := s.entries[port]; ok && e.forward.Status != status {
			e.forward.Status = status
			changed = true
		}
	}
	if changed {
		s.notifyLocked()
	}
}

// Reachable dials the loopback port over IPv4, then IPv6.
func Reachable(ctx context.Context, port int) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	conn, err := dialLoopback(ctx, port)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Dial connects to a forwarded port for the gateway; a port that is not
// forwarded is ErrNotFound and is never dialled.
func (s *Service) Dial(ctx context.Context, port int) (net.Conn, error) {
	if f, _, ok := s.Lookup(port); !ok || f.Mode == ModeCloudflare {
		return nil, fmt.Errorf("%w: %d", ErrNotFound, port)
	}
	return dialLoopback(ctx, port)
}

// dialLoopback connects to the port on 127.0.0.1, falling back to [::1] for
// servers that bind only the IPv6 loopback. It never dials another host.
func dialLoopback(ctx context.Context, port int) (net.Conn, error) {
	var d net.Dialer
	p := strconv.Itoa(port)
	conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", p))
	if err == nil {
		return conn, nil
	}
	if conn, err6 := d.DialContext(ctx, "tcp6", net.JoinHostPort("::1", p)); err6 == nil {
		return conn, nil
	}
	return nil, err
}
