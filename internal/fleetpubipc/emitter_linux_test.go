//go:build linux

package fleetpubipc

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestPublicationEmitterNativeReceiverAndRunDeath(t *testing.T) {
	life, cancel := context.WithCancel(context.Background())
	defer cancel()
	node, child := localPair(t)
	var r Receiver
	l, err := r.Start(life, "00000000000000000000000000000001", node)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newWorkerEmitter(life, child, "00000000000000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	dead := make(chan struct{})
	close(dead)
	if err := e.track("term", "stale", dead); err == nil {
		t.Fatal("retired run announced")
	}
	run := make(chan struct{})
	if err := e.track("term", "active", run); err != nil {
		t.Fatal(err)
	}
	await(t, l.Changes())
	snap := l.Snapshot()
	if len(snap) != 1 || snap[0].Run != "active" {
		t.Fatal("missing bound LIVE")
	}
	if err := e.track("term", "active", run); err == nil {
		t.Fatal("duplicate announcement")
	}
	close(run)
	await(t, snap[0].Context.Done())
	if len(l.Snapshot()) != 0 {
		t.Fatal("ended run remained visible")
	}
	cancel()
	await(t, l.Released())
	await(t, e.Done())
}

func TestPublicationEmitterRejectsUnexpectedPeerWrite(t *testing.T) {
	node, child := localPair(t)
	conn, err := net.FileConn(node)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	e, err := newWorkerEmitter(context.Background(), child, "00000000000000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFrame(conn)
	if err != nil || f.Kind != Hello {
		t.Fatalf("expected HELLO: %v", err)
	}
	if _, err := conn.Write([]byte{255}); err != nil {
		t.Fatal(err)
	}
	await(t, e.Done())
	if err := e.track("term", "run", make(chan struct{})); err == nil {
		t.Fatal("dead generation wrote evidence")
	}
}
