//go:build linux

package multigate

import (
	"context"
	"sync"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
)

const maxPublishedGrantTerminals = 1024

// NodeGrantTerminals binds trusted local terminal publications to one target
// node's administrator-managed grant inventory. No attach can create a terminal.
type NodeGrantTerminals struct {
	node      string
	inventory nodeGrantInventory
	nss       nodegrant.CheckAccount
	mu        sync.Mutex
	items     map[grantTerminalKey]*grantTerminal
}

type nodeGrantInventory interface {
	Check(context.Context, string, string, nodegrant.CheckAccount) (nodegrant.Ticket, nodegrant.Account, error)
	Register(nodegrant.Ticket) (<-chan struct{}, error)
}

type grantTerminalKey struct{ grant, terminal string }
type grantTerminal struct {
	worker, run string
	owner       nodegrant.Account
	grantDone   <-chan struct{}
	life        grantTerminalLifetime
}
type grantTerminalLifetime struct {
	context.Context
	grant   <-chan struct{}
	runDone <-chan struct{}
}

func (l grantTerminalLifetime) Err() error {
	select {
	case <-l.grant:
		return context.Canceled
	case <-l.runDone:
		return context.Canceled
	default:
		return l.Context.Err()
	}
}

func NewNodeGrantTerminals(node string, inventory *nodegrant.Inventory, lookup nodegrant.CheckAccount) (*NodeGrantTerminals, error) {
	if !safeNodeRef(node) || inventory == nil || lookup == nil {
		return nil, multiregistry.ErrInvalid
	}
	return &NodeGrantTerminals{node: node, inventory: inventory, nss: lookup, items: make(map[grantTerminalKey]*grantTerminal)}, nil
}

// NewFleetNodeWithNodeGrants is an explicit opt-in composition. This requires
// a target-local publisher and cannot be combined with an injected bypass.
func NewFleetNodeWithNodeGrants(c FleetNodeConfig, grants *NodeGrantTerminals) (*FleetNode, error) {
	if grants == nil || c.Policy != nil || c.NodeID != grants.node {
		return nil, multiregistry.ErrInvalid
	}
	c.Policy = grants.Policy
	return NewFleetNode(c)
}

// Publish is callable only by a trusted local owner of the actual terminal.
// Use its native lifetime, not an HTTP/attach deadline; callers may release
// even before the first attach. No remote endpoint calls Publish.
func (g *NodeGrantTerminals) Publish(ctx context.Context, grantID, terminalID, workerGeneration, runGeneration string, owner nodegrant.Account, terminalLife context.Context) (release func(), err error) {
	return g.publish(ctx, grantID, terminalID, workerGeneration, runGeneration, owner, terminalLife, nil)
}

func (g *NodeGrantTerminals) publish(ctx context.Context, grantID, terminalID, workerGeneration, runGeneration string, owner nodegrant.Account, terminalLife context.Context, runDone <-chan struct{}) (release func(), err error) {
	return g.publishPinned(ctx, grantID, terminalID, workerGeneration, runGeneration, owner, terminalLife, runDone, nil)
}

func (g *NodeGrantTerminals) publishPinned(ctx context.Context, grantID, terminalID, workerGeneration, runGeneration string, owner nodegrant.Account, terminalLife context.Context, runDone, expectedGrantDone <-chan struct{}) (release func(), err error) {
	if g == nil || ctx == nil || terminalLife == nil || terminalLife.Err() != nil || !safeNodeRef(grantID) || !safeNodeRef(terminalID) || !validGeneration(workerGeneration) || !safeNodeRef(runGeneration) || !validUser(owner.Name) {
		return nil, multiregistry.ErrAttachment
	}
	ticket, account, err := g.inventory.Check(ctx, g.node, grantID, g.nss)
	if err != nil || account != owner {
		return nil, multiregistry.ErrAttachment
	}
	key := grantTerminalKey{grantID, terminalID}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.items) >= maxPublishedGrantTerminals || g.items[key] != nil || ctx.Err() != nil || terminalLife.Err() != nil {
		return nil, multiregistry.ErrAttachment
	}
	done, err := g.inventory.Register(ticket)
	if err != nil || (expectedGrantDone != nil && done != expectedGrantDone) {
		return nil, multiregistry.ErrAttachment
	}
	life, cancel := context.WithCancel(terminalLife)
	record := &grantTerminal{workerGeneration, runGeneration, owner, done, grantTerminalLifetime{life, done, runDone}}
	if record.life.Err() != nil {
		cancel()
		return nil, multiregistry.ErrAttachment
	}
	g.items[key] = record
	var once sync.Once
	release = func() {
		once.Do(func() {
			cancel()
			g.mu.Lock()
			if g.items[key] == record {
				delete(g.items, key)
			}
			g.mu.Unlock()
		})
	}
	go func() {
		select {
		case <-life.Done():
		case <-done:
		case <-runDone:
		}
		release()
	}()
	return release, nil
}

// Policy performs new NSS verification on every attach. The existing
// NodeBrokerLookup independently revalidates uncached PAM/account/worker
// status and cancels that call and live transport on returned lifetime end.
func (g *NodeGrantTerminals) Policy(ctx context.Context, grantID, terminalID string) (LocalTerminalGrant, error) {
	if g == nil || ctx == nil || ctx.Err() != nil {
		return LocalTerminalGrant{}, multiregistry.ErrAttachment
	}
	key := grantTerminalKey{grantID, terminalID}
	g.mu.Lock()
	r := g.items[key]
	g.mu.Unlock()
	if r == nil || r.life.Err() != nil {
		return LocalTerminalGrant{}, multiregistry.ErrAttachment
	}
	ticket, account, err := g.inventory.Check(ctx, g.node, grantID, g.nss)
	if err != nil || account != r.owner {
		return LocalTerminalGrant{}, multiregistry.ErrAttachment
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	done, err := g.inventory.Register(ticket)
	if err != nil || done != r.grantDone || g.items[key] != r || r.life.Err() != nil || ctx.Err() != nil {
		return LocalTerminalGrant{}, multiregistry.ErrAttachment
	}
	return LocalTerminalGrant{
		NodeID: g.node, Subject: grantID, Owner: User{UID: account.UID, GID: account.GID, Name: account.Name},
		WorkerGeneration: r.worker, TerminalID: terminalID, RunGeneration: r.run, Lifetime: r.life,
	}, nil
}
