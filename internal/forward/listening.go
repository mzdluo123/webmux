package forward

import (
	"slices"

	"github.com/rainchan/webmux/internal/procpeek"
)

// ListeningPortsSupported reports whether the platform supports discovery.
const ListeningPortsSupported = procpeek.ListeningPortsSupported

// ListeningPort is a TCP listener owned by a session process tree.
type ListeningPort = procpeek.ListeningPort

// ListeningPorts returns a caller-owned snapshot of the discovery cache.
func (s *Service) ListeningPorts(id string) []ListeningPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.listening[id])
}

// scanPorts runs only while the forward feature is constructed. Process and
// descriptor I/O never holds the manager, session or forward lock.
func (s *Service) scanPorts(scanner *procpeek.PortScanner) {
	if s.manager == nil {
		return
	}
	roots := s.manager.ProcessRoots()
	var pids []int
	for _, sessionRoots := range roots {
		pids = append(pids, sessionRoots...)
	}
	if len(pids) == 0 {
		s.mu.Lock()
		prev := s.listening
		if len(prev) > 0 {
			s.listening = make(map[string][]ListeningPort)
		}
		s.mu.Unlock()
		for id, ports := range prev {
			if len(ports) > 0 {
				s.manager.Notify(id)
			}
		}
		return
	}
	found := scanner.Scan(procpeek.NewSnapshot(procpeek.Processes()), pids)
	next := make(map[string][]ListeningPort, len(roots))
	for id, sessionRoots := range roots {
		var raw []ListeningPort
		for _, pid := range sessionRoots {
			raw = append(raw, found[pid]...)
		}
		next[id] = procpeek.FilterListeningPorts(raw, s.exclude)
	}
	var changed []string
	s.mu.Lock()
	for id, ports := range next {
		if !slices.Equal(s.listening[id], ports) {
			changed = append(changed, id)
		}
	}
	s.listening = next
	s.mu.Unlock()
	// Cache commits precede notifications on the common session event source.
	for _, id := range changed {
		s.manager.Notify(id)
	}
}
