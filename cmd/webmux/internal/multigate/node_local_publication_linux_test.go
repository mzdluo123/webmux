//go:build linux

package multigate

import (
	"context"
	"testing"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
)

func TestGrantPublicationDiesWithExactRunBeforeScheduler(t *testing.T) {
	ctx := context.Background()
	a := &adapterInventory{done: make(chan struct{}), owner: nodegrant.Account{Name: "user-b", UID: 16701, GID: 16702}}
	g := &NodeGrantTerminals{node: "node-b", inventory: a, items: make(map[grantTerminalKey]*grantTerminal)}
	const worker = "00000000000000000000000000000001"
	if p, err := NewLocalFleetPublisher(false, g, worker, a.owner, ctx); p != nil || err == nil {
		t.Fatal("default publisher was enabled")
	}
	closed := make(chan struct{})
	close(closed)
	if _, err := g.publish(ctx, "grant-b", "terminal-b", worker, "retired", a.owner, ctx, closed); err == nil {
		t.Fatal("a retired run was published")
	}
	run := make(chan struct{})
	release, err := g.publish(ctx, "grant-b", "terminal-b", worker, "first-run", a.owner, ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	binding, err := g.Policy(ctx, "grant-b", "terminal-b")
	if err != nil {
		t.Fatal(err)
	}
	close(run)
	if binding.Lifetime.Err() == nil {
		t.Fatal("retired run still authorized")
	}
	if _, err := g.Policy(ctx, "grant-b", "terminal-b"); err == nil {
		t.Fatal("new attach accepted after run retirement")
	}
	select {
	case <-binding.Lifetime.Done():
	case <-time.After(time.Second):
		t.Fatal("active attach was not canceled")
	}
}
