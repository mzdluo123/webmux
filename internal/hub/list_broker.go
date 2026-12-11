package hub

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/wire"
)

type lazyJSON struct {
	once sync.Once
	data []byte
	err  error
}

func (l *lazyJSON) bytes(event contract.SessionEvent) ([]byte, error) {
	l.once.Do(func() {
		l.data, l.err = json.Marshal(event)
	})
	return l.data, l.err
}

type brokerEvent struct {
	event contract.SessionEvent
	raw   *lazyJSON
}

type brokerSub struct {
	Out    chan brokerEvent
	Slow   chan struct{}
	failed bool
}

func (s *brokerSub) enqueueLocked(ev brokerEvent) {
	if s.failed {
		return
	}
	select {
	case s.Out <- ev:
	default:
		s.failed = true
		close(s.Slow)
	}
}

// ListBroker shares one session.ListObserver projection, projected session
// state, and lazily cached JSON serialization across concurrent /ws/sessions
// clients.
//
// Lock order is strictly subMu -> manager.mu -> mu. Observe runs under
// manager.mu and only acquires mu, never subMu or manager methods.
type ListBroker struct {
	manager *session.Manager
	opts    Options

	subMu       sync.Mutex
	stopObserve func()

	mu       sync.Mutex
	subs     map[*brokerSub]struct{}
	sessions map[string]contract.SessionInfo
}

var _ session.ListObserver = (*ListBroker)(nil)

// NewListBroker constructs a shared session-list fan-out broker for manager.
func NewListBroker(manager *session.Manager, opts Options) *ListBroker {
	return &ListBroker{
		manager: manager,
		opts:    opts,
		subs:    make(map[*brokerSub]struct{}),
	}
}

// Observe projects each manager event once, updates the broker's projected
// session snapshot atomically under mu, and fans out to every active subscriber.
func (b *ListBroker) Observe(event session.Event) {
	value := wire.SessionEvent(event, b.opts.Project)
	ev := brokerEvent{event: value}
	if value.Type != "snapshot" {
		ev.raw = &lazyJSON{}
	}
	b.mu.Lock()
	b.applyLocked(value)
	for sub := range b.subs {
		sub.enqueueLocked(ev)
	}
	b.mu.Unlock()
}

func (b *ListBroker) applyLocked(value contract.SessionEvent) {
	switch value.Type {
	case "snapshot":
		next := make(map[string]contract.SessionInfo, len(value.Sessions))
		for _, info := range value.Sessions {
			next[info.ID] = info
		}
		b.sessions = next
	case "removed":
		delete(b.sessions, value.ID)
	default:
		if value.Session != nil {
			if b.sessions == nil {
				b.sessions = make(map[string]contract.SessionInfo)
			}
			b.sessions[value.Session.ID] = *value.Session
		}
	}
}

func (b *ListBroker) subscribe() (*brokerSub, func()) {
	b.subMu.Lock()
	defer b.subMu.Unlock()

	sub := &brokerSub{
		Out:  make(chan brokerEvent, projectedListQueueCapacity),
		Slow: make(chan struct{}),
	}
	if b.stopObserve == nil {
		b.mu.Lock()
		b.subs[sub] = struct{}{}
		b.mu.Unlock()
		b.stopObserve = b.manager.Observe(b)
		return sub, func() { b.unsubscribe(sub) }
	}

	// Capture the projected snapshot and register sub atomically under mu so
	// no event can be replayed out of order or missed across the boundary.
	b.mu.Lock()
	snap := make([]contract.SessionInfo, 0, len(b.sessions))
	for _, info := range b.sessions {
		snap = append(snap, info)
	}
	sub.Out <- brokerEvent{event: contract.SessionEvent{Type: "snapshot", Sessions: snap}}
	b.subs[sub] = struct{}{}
	b.mu.Unlock()
	return sub, func() { b.unsubscribe(sub) }
}

func (b *ListBroker) unsubscribe(sub *brokerSub) {
	b.subMu.Lock()
	defer b.subMu.Unlock()

	b.mu.Lock()
	delete(b.subs, sub)
	empty := len(b.subs) == 0
	b.mu.Unlock()

	if empty && b.stopObserve != nil {
		stop := b.stopObserve
		b.stopObserve = nil
		stop()
		b.mu.Lock()
		if len(b.subs) == 0 {
			b.sessions = nil
		}
		b.mu.Unlock()
	}
}

// Serve streams session list snapshots and updates over c using the broker's
// shared projection and marshaling.
func (b *ListBroker) Serve(ctx context.Context, c MessageConn) {
	ctx, cancel := context.WithCancel(ctx)
	var changes <-chan struct{}
	if b.opts.SubscribeForwards != nil {
		var stop func()
		changes, stop = b.opts.SubscribeForwards()
		defer stop()
	}
	sub, stop := b.subscribe()
	defer stop()
	reader := c.CloseRead(ctx)
	defer func() { cancel(); _ = c.CloseNow() }()

	writeBytes := func(data []byte, err error) bool {
		if err != nil || Write(ctx, c, MessageText, data) != nil {
			_ = c.Close(StatusSlowClient, "write timeout")
			return false
		}
		return true
	}
	send := func(event contract.SessionEvent) bool {
		data, err := json.Marshal(event)
		return writeBytes(data, err)
	}
	forwards := func() []contract.Forward {
		if b.opts.Forwards != nil {
			return b.opts.Forwards()
		}
		return []contract.Forward{}
	}

	var view activeView
	var first brokerEvent
	select {
	case <-reader.Done():
		return
	case <-sub.Slow:
		_ = c.Close(StatusSlowClient, "slow client")
		return
	case first = <-sub.Out:
	}
	snapshot := view.filter(first.event)
	snapshot.Forwards = forwards()
	if !send(snapshot) {
		return
	}
	for {
		select {
		case <-reader.Done():
			return
		case <-sub.Slow:
			_ = c.Close(StatusSlowClient, "slow client")
			return
		case msg := <-sub.Out:
			projected, ok, unmodified := view.eventDetail(msg.event)
			if !ok {
				continue
			}
			if unmodified && msg.raw != nil {
				data, err := msg.raw.bytes(msg.event)
				if !writeBytes(data, err) {
					return
				}
			} else if !send(projected) {
				return
			}
		case <-changes:
			if !send(contract.SessionEvent{Type: "forwards", Forwards: forwards()}) {
				return
			}
		}
	}
}
