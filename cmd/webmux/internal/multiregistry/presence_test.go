package multiregistry

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func presenceNext(t *testing.T, out <-chan []FleetPresence) []FleetPresence {
	t.Helper()
	select {
	case result, ok := <-out:
		if !ok {
			t.Fatal("unexpected close")
		}
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("missing update")
	}
	return nil
}

func presenceClosed(t *testing.T, out <-chan []FleetPresence) {
	t.Helper()
	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("unexpected update")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream failed to release")
	}
}

func TestFleetPresenceProjection(t *testing.T) {
	svc, stop := context.WithCancel(context.Background())
	defer stop()
	f, err := NewPrivateFleet("/test", []Enrollment{
		{Worker: Worker{ID: "visible", Label: "Public name"}, ControlDigest: [32]byte{1}},
		{Worker: Worker{ID: "hidden", Label: "Private label"}, ControlDigest: [32]byte{2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	hub, err := f.StartPresenceHub(svc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.StartPresenceHub(svc); err != ErrBusy {
		t.Fatal("allowed second event consumer")
	}
	session, logout := context.WithCancel(svc)
	defer logout()
	policy, revoke := context.WithCancel(svc)
	defer revoke()
	out, err := hub.SubscribeAuthorized(svc, session, policy, "session", []string{"unknown", "visible", "visible"})
	if err != nil {
		t.Fatal(err)
	}
	initial := presenceNext(t, out)
	msg, err := json.Marshal(initial)
	if err != nil || string(msg) != `[{"id":"visible","label":"Public name","status":"offline"}]` {
		t.Fatalf("unsafe/bad projection: %s", msg)
	}

	hidden, _ := f.control.registry.Connect("hidden")
	f.control.dirty()
	select {
	case <-out:
		t.Fatal("hidden availability leaked")
	case <-time.After(35 * time.Millisecond):
	}
	visible, _ := f.control.registry.Connect("visible")
	f.control.dirty()
	online := presenceNext(t, out)
	if len(online) != 1 || online[0].Status != "online" {
		t.Fatal(online)
	}
	online[0].Label = "consumer mutation"
	f.control.registry.Disconnect(visible)
	f.control.registry.Disconnect(hidden)
	f.control.dirty()
	if next := presenceNext(t, out); len(next) != 1 || next[0] != initial[0] {
		t.Fatal(next)
	}
	revoke()
	presenceClosed(t, out)

	out, err = hub.SubscribeAuthorized(svc, session, svc, "session", nil)
	if err != nil {
		t.Fatal(err)
	}
	if next := presenceNext(t, out); next == nil || len(next) != 0 {
		t.Fatalf("wanted non-null empty JSON array: %#v", next)
	}
	logout()
	presenceClosed(t, out)
}

func TestFleetPresenceBoundsAndUnreadCancellation(t *testing.T) {
	svc, stop := context.WithCancel(context.Background())
	defer stop()
	f, err := NewPrivateFleet("", []Enrollment{{Worker: Worker{ID: "node", Label: "Node"}, ControlDigest: [32]byte{1}}})
	if err != nil {
		t.Fatal(err)
	}
	h, err := f.StartPresenceHub(svc)
	if err != nil {
		t.Fatal(err)
	}
	request, cancel := context.WithCancel(svc)
	defer cancel()
	streams := make([]<-chan []FleetPresence, 0, maxPresencePerSession)
	for i := 0; i < maxPresencePerSession; i++ {
		out, err := h.SubscribeAuthorized(request, svc, svc, "id", nil)
		if err != nil {
			t.Fatal(err)
		}
		streams = append(streams, out)
	}
	if _, err := h.SubscribeAuthorized(request, svc, svc, "id", nil); err != ErrBusy {
		t.Fatal(err)
	}
	cancel()
	for _, out := range streams {
		presenceClosed(t, out)
	}
	out, err := h.SubscribeAuthorized(svc, svc, svc, "id", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = presenceNext(t, out)
	stop()
	presenceClosed(t, out)
}
