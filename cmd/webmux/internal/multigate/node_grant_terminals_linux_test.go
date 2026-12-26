//go:build linux

package multigate

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
)

type adapterInventory struct {
	mu        sync.Mutex
	done      chan struct{}
	owner     nodegrant.Account
	nssDenied bool
}

func (a *adapterInventory) Check(ctx context.Context, node, id string, _ nodegrant.CheckAccount) (nodegrant.Ticket, nodegrant.Account, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil || node != "node-b" || id != "grant-b" || a.nssDenied {
		return nodegrant.Ticket{}, nodegrant.Account{}, multiregistry.ErrAttachment
	}
	return nodegrant.Ticket{}, a.owner, nil
}
func (a *adapterInventory) Register(nodegrant.Ticket) (<-chan struct{}, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.done, nil
}
func TestNodeGrantsExistingTerminalLifetime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &adapterInventory{done: make(chan struct{}), owner: nodegrant.Account{Name: "user-b", UID: 16701, GID: 16702}}
	g := &NodeGrantTerminals{node: "node-b", inventory: a, items: make(map[grantTerminalKey]*grantTerminal)}
	const worker = "00000000000000000000000000000001"
	if _, err := g.Policy(ctx, "grant-b", "terminal-b"); err == nil {
		t.Fatal("unpublished terminal")
	}
	if _, err := g.Publish(ctx, "grant-a", "terminal-b", worker, "run-b", a.owner, ctx); err == nil {
		t.Fatal("wrong grant")
	}
	release, err := g.Publish(ctx, "grant-b", "terminal-b", worker, "run-b", a.owner, ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err = g.Publish(ctx, "grant-b", "terminal-b", worker, "other-run", a.owner, ctx); err == nil {
		t.Fatal("overwrote existing run")
	}
	ticket, err := g.Policy(ctx, "grant-b", "terminal-b")
	if err != nil || ticket.Owner.UID != a.owner.UID || ticket.Owner.GID != a.owner.GID || ticket.WorkerGeneration != worker || ticket.RunGeneration != "run-b" || ticket.Subject != "grant-b" {
		t.Fatal("incorrect bound grant")
	}
	a.mu.Lock()
	a.nssDenied = true
	a.mu.Unlock()
	if _, err = g.Policy(ctx, "grant-b", "terminal-b"); err == nil {
		t.Fatal("missing current NSS accepted")
	}
	a.mu.Lock()
	a.nssDenied = false
	close(a.done)
	a.done = make(chan struct{})
	a.mu.Unlock()
	if ticket.Lifetime.Err() == nil {
		t.Fatal("revoked grant still usable")
	}
	if _, err = g.Policy(ctx, "grant-b", "terminal-b"); err == nil {
		t.Fatal("replacement grant revived old terminal")
	}
	select {
	case <-ticket.Lifetime.Done():
	case <-time.After(time.Second):
		t.Fatal("revocation did not signal lifetime")
	}
	release()
	g.mu.Lock()
	count := len(g.items)
	g.mu.Unlock()
	if count != 0 {
		t.Fatal("publication not released")
	}
	cancel()
	if _, err = g.Publish(ctx, "grant-b", "terminal-b", worker, "run-new", a.owner, ctx); err == nil {
		t.Fatal("canceled publication")
	}
}
