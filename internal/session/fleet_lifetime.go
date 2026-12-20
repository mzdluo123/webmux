package session

// FleetRunPin is an in-process capability from the actual session, not a
// request-supplied generation. Done stops when this exact PTY run stops;
// a retained shell session can outlive it or start an unrelated replacement.
type FleetRunPin struct {
	id, generation string
	done           <-chan struct{}
}

func (p FleetRunPin) ID() string            { return p.id }
func (p FleetRunPin) Generation() string    { return p.generation }
func (p FleetRunPin) Done() <-chan struct{} { return p.done }

// PinLiveFleetRun only observes an existing PTY. It does not start, attach,
// reload or publish anything and ordinary session paths never call it.
func (s *Session) PinLiveFleetRun() (FleetRunPin, bool) {
	if s == nil {
		return FleetRunPin{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.run == nil || s.run.moved || s.run.done == nil || s.info.Generation == "" || s.info.ID == "" {
		return FleetRunPin{}, false
	}
	select {
	case <-s.run.done:
		return FleetRunPin{}, false
	default:
		return FleetRunPin{s.info.ID, s.info.Generation, s.run.done}, true
	}
}
