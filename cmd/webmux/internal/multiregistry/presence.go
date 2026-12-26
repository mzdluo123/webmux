package multiregistry

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// FleetPresence is the only browser-safe projection of a worker. ID is an operator-enrolled opaque identifier.
type FleetPresence struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
}

const maxPresenceSubscribers = 128
const maxPresencePerSession = 4

// PresenceHub is an internal composition primitive, not an HTTP handler.
type PresenceHub struct {
	endpoint *Endpoint
	service  context.Context
	mu       sync.Mutex
	live     map[string]bool
	changed  chan struct{}
	total    int
	sessions map[string]int
}

// StartPresenceHub exclusively consumes this fleet's private dirty signal.
// The service context must own the complete fleet lifecycle.
func (f *PrivateFleet) StartPresenceHub(service context.Context) (*PresenceHub, error) {
	if f == nil || f.control == nil || service == nil || service.Err() != nil {
		return nil, ErrInvalid
	}
	e := f.control
	e.mu.Lock()
	if e.presenceOwned {
		e.mu.Unlock()
		return nil, ErrBusy
	}
	e.presenceOwned = true
	e.mu.Unlock()
	h := &PresenceHub{endpoint: e, service: service, changed: make(chan struct{}), sessions: make(map[string]int)}
	h.refresh()
	go func() {
		for {
			select {
			case <-service.Done():
				return
			case <-e.Changes():
				h.refresh()
			}
		}
	}()
	return h, nil
}

func (h *PresenceHub) refresh() {
	workers := h.endpoint.LiveWorkers()
	live := make(map[string]bool, len(workers))
	for _, worker := range workers {
		live[worker.ID] = true
	}
	h.mu.Lock()
	h.live = live
	close(h.changed)
	h.changed = make(chan struct{})
	h.mu.Unlock()
}

// SubscribeAuthorized is only for a verified server-side adapter. allowed is
// the authoritative visibility set (including offline eligible nodes); policy
// must cancel its authorization context on changes. A terminated stream must
// reauthorize; presence never authorizes opening a terminal.
func (h *PresenceHub) SubscribeAuthorized(request, session, authorization context.Context, sessionID string, allowed []string) (<-chan []FleetPresence, error) {
	if h == nil || request == nil || session == nil || authorization == nil ||
		request.Err() != nil || session.Err() != nil || authorization.Err() != nil ||
		h.service.Err() != nil || !cleanRef(sessionID) || len(allowed) > MaxWorkers {
		return nil, ErrAttachment
	}

	h.mu.Lock()
	if h.total >= maxPresenceSubscribers || h.sessions[sessionID] >= maxPresencePerSession {
		h.mu.Unlock()
		return nil, ErrBusy
	}
	h.total++
	h.sessions[sessionID]++
	h.mu.Unlock()

	// enrolled is immutable after construction. Only server-owned display
	// metadata enters the projection; unknown and duplicate IDs are ignored.
	entries := make([]FleetPresence, 0, len(allowed))
	seen := make(map[string]bool, len(allowed))
	for _, id := range allowed {
		if !identifier.MatchString(id) || seen[id] {
			continue
		}
		if w, ok := h.endpoint.registry.enrolled[id]; ok {
			entries = append(entries, FleetPresence{ID: w.ID, Label: w.Label})
			seen[id] = true
		}
	}
	slices.SortFunc(entries, func(a, b FleetPresence) int { return strings.Compare(a.ID, b.ID) })
	ctx, cancel := context.WithCancel(request)
	stopSession := context.AfterFunc(session, cancel)
	stopPolicy := context.AfterFunc(authorization, cancel)
	stopService := context.AfterFunc(h.service, cancel)
	alive := func() bool {
		return ctx.Err() == nil && session.Err() == nil && authorization.Err() == nil && h.service.Err() == nil
	}
	out := make(chan []FleetPresence)
	go func() {
		defer func() {
			stopService()
			stopPolicy()
			stopSession()
			cancel()
			h.mu.Lock()
			h.total--
			if h.sessions[sessionID]--; h.sessions[sessionID] == 0 {
				delete(h.sessions, sessionID)
			}
			h.mu.Unlock()
			close(out)
		}()
		var sent []FleetPresence
		first := true
		for alive() {
			h.mu.Lock()
			live, changed := h.live, h.changed
			h.mu.Unlock()
			next := make([]FleetPresence, len(entries))
			copy(next, entries)
			for i := range next {
				next[i].Status = "offline"
				if live[next[i].ID] {
					next[i].Status = "online"
				}
			}
			if first || !slices.Equal(sent, next) {
				// Keep comparison memory private from subscribers.
				nextSent := slices.Clone(next)
				select {
				case <-ctx.Done():
					return
				case <-changed:
					continue
				case out <- next:
					sent, first = nextSent, false
				}
			} else {
				select {
				case <-ctx.Done():
					return
				case <-changed:
				}
			}
		}
	}()
	return out, nil
}
