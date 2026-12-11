package hub

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/wire"
)

type stubMessageConn struct {
	mu       sync.Mutex
	messages [][]byte
	closed   chan struct{}
	once     sync.Once
	notify   chan struct{}
}

func newStubMessageConn() *stubMessageConn {
	return &stubMessageConn{
		closed: make(chan struct{}),
		notify: make(chan struct{}, 32),
	}
}

func (c *stubMessageConn) Read(ctx context.Context) (MessageType, []byte, error) {
	select {
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	case <-c.closed:
		return 0, nil, context.Canceled
	}
}

func (c *stubMessageConn) Write(_ context.Context, _ MessageType, p []byte) error {
	c.mu.Lock()
	c.messages = append(c.messages, append([]byte(nil), p...))
	c.mu.Unlock()
	select {
	case c.notify <- struct{}{}:
	default:
	}
	return nil
}

func (c *stubMessageConn) CloseRead(ctx context.Context) context.Context {
	rctx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-ctx.Done():
		case <-c.closed:
		}
		cancel()
	}()
	return rctx
}

func (c *stubMessageConn) Close(StatusCode, string) error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *stubMessageConn) CloseNow() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *stubMessageConn) SetReadLimit(int64) {}

func (c *stubMessageConn) waitCount(t *testing.T, want int) []contract.SessionEvent {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		c.mu.Lock()
		n := len(c.messages)
		c.mu.Unlock()
		if n >= want {
			break
		}
		select {
		case <-c.notify:
		case <-deadline:
			t.Fatalf("timed out waiting for %d messages, got %d", want, n)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]contract.SessionEvent, 0, len(c.messages))
	for _, raw := range c.messages {
		var ev contract.SessionEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		out = append(out, ev)
	}
	return out
}

func TestListBrokerFansOutSingleProjection(t *testing.T) {
	m := session.NewManager(session.Options{DefaultCwd: t.TempDir()})
	defer m.Shutdown(context.Background())

	var projectCalls atomic.Int64
	broker := NewListBroker(m, Options{
		Project: func(info session.Info) contract.SessionInfo {
			projectCalls.Add(1)
			return wire.Session(info)
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	conns := make([]*stubMessageConn, 4)
	var wg sync.WaitGroup
	for i := range conns {
		conns[i] = newStubMessageConn()
		wg.Add(1)
		go func(c *stubMessageConn) {
			defer wg.Done()
			broker.Serve(ctx, c)
		}(conns[i])
		events := conns[i].waitCount(t, 1)
		if events[0].Type != "snapshot" {
			t.Fatalf("client %d first event = %q, want snapshot", i, events[0].Type)
		}
	}

	before := projectCalls.Load()
	m.NotifyRemoved("s-gone")
	for i, c := range conns {
		events := c.waitCount(t, 2)
		if events[1].Type != "removed" || events[1].ID != "s-gone" {
			t.Fatalf("client %d second event = %+v", i, events[1])
		}
	}
	// Publish a session event directly through Observe to verify single projection across 4 clients.
	broker.Observe(session.Event{
		Type:    "updated",
		Session: &session.Info{ID: "s-1", Title: "hello"},
	})
	for i, c := range conns {
		events := c.waitCount(t, 3)
		if events[2].Type != "updated" || events[2].Session == nil || events[2].Session.ID != "s-1" {
			t.Fatalf("client %d third event = %+v", i, events[2])
		}
	}
	if got := projectCalls.Load() - before; got != 1 {
		t.Fatalf("project called %d times for 1 event across 4 clients, want 1", got)
	}

	cancel()
	wg.Wait()
}
