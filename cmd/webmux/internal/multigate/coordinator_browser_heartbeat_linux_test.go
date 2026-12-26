//go:build linux

package multigate

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type heartbeatTestWire struct {
	nodeTerminalWire
	send chan string
	ping func(context.Context) error
}

func (w heartbeatTestWire) Ping(ctx context.Context) error { return w.ping(ctx) }
func (w heartbeatTestWire) Write(ctx context.Context, t websocket.MessageType, p []byte) error {
	if t != websocket.MessageText {
		return errors.New("wrong message type")
	}
	select {
	case w.send <- string(p):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestFleetBrowserHeartbeatAckAndCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := heartbeatTestWire{send: make(chan string), ping: func(ctx context.Context) error {
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) > fleetBrowserIO {
			return errors.New("unbounded ping")
		}
		return nil
	}}
	done := make(chan struct{})
	go func() {
		serveFleetBrowserHeartbeat(ctx, w, time.Millisecond)
		close(done)
	}()
	select {
	case payload := <-w.send:
		if payload != "{\"heartbeat\":true}" {
			t.Fatalf("unexpected heartbeat payload %q", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("heartbeat not delivered")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("keepalive outlived caller")
	}
}

func TestFleetBrowserHeartbeatFailedPingNeverWaxesLive(t *testing.T) {
	t.Parallel()
	w := heartbeatTestWire{send: make(chan string, 1), ping: func(context.Context) error {
		return errors.New("no pong")
	}}
	serveFleetBrowserHeartbeat(t.Context(), w, time.Millisecond)
	select {
	case <-w.send:
		t.Fatal("failed ping announced a live connection")
	default:
	}
}
