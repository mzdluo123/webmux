//go:build linux

package multigate

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
	"github.com/rainchan/webmux/internal/fleetlocal"
	"github.com/rainchan/webmux/internal/fleetpubipc"
)

const maxPublicationWorkers = 128

// FleetPublicationRuntime is a private Linux startup composition. The node
// supervisor supplies the exact inherited control socket and broker PID. No
// pathname, browser input, TCP listener, or terminal spawn can choose it.
type FleetPublicationRuntime struct {
	node    *FleetNode
	grants  *NodeGrantTerminals
	broker  *NodeBrokerLookup
	gid     uint32
	mu      sync.Mutex
	workers map[nodegrant.Account]*NodeSelection
}

func NewFleetPublicationRuntime(c FleetNodeConfig, grants *NodeGrantTerminals) (*FleetPublicationRuntime, error) {
	if !c.Enabled || grants == nil || grants.nss == nil || c.WorkerDir != fleetlocal.OrdinaryDir {
		return nil, multiregistry.ErrInvalid
	}
	node, err := NewFleetNodeWithNodeGrants(c, grants)
	if err != nil {
		return nil, err
	}
	broker, err := NewNodeBrokerLookup(c.NodeID, c.WorkerDir, LocalLauncher{Socket: c.LauncherSocket}, grants.Policy)
	if err != nil {
		return nil, err
	}
	return &FleetPublicationRuntime{node: node, grants: grants, broker: broker, gid: c.GatewayGID,
		workers: make(map[nodegrant.Account]*NodeSelection)}, nil
}

// Run consumes the dedicated control connection. A lost broker channel
// retires all its evidence and stops the affected node's outbound WSS service.
func (r *FleetPublicationRuntime) Run(parent context.Context, control *net.UnixConn, brokerPID int32) error {
	if r == nil || parent == nil || parent.Err() != nil || control == nil || brokerPID <= 0 {
		if control != nil {
			_ = control.Close()
		}
		return multiregistry.ErrInvalid
	}
	service, cancel := context.WithCancel(parent)
	defer cancel()
	results := make(chan error, 2)
	var owners sync.WaitGroup
	owners.Go(func() { results <- fleetpubipc.ReceiveNodeHandoffs(service, control, brokerPID, r.admit) })
	owners.Go(func() {
		results <- r.node.control.RunDataWithSelection(service, r.node.dataURL, r.node.prepare, r.SelectExisting)
	})
	result := <-results
	cancel()
	_ = control.Close()
	owners.Wait() // Join teardown separately; the first result is authoritative.
	return result
}

// SelectExisting is an independently authorized trusted node operation.
// Remote attach continues to use ordinary current policy and can never call
// this method implicitly, including during transport reconnect.
func (r *FleetPublicationRuntime) SelectExisting(ctx context.Context, s multiregistry.DataSpec) error {
	if r == nil || ctx == nil || ctx.Err() != nil || s.Worker != r.grants.node || !safeNodeRef(s.Principal) || !multiregistry.ValidSourceIP(s.SourceIP) {
		return multiregistry.ErrAttachment
	}
	ticket, account, err := r.grants.inventory.Check(ctx, s.Worker, s.Principal, r.grants.nss)
	if err != nil {
		return multiregistry.ErrAttachment
	}
	grant, err := r.grants.inventory.Register(ticket)
	if err != nil || stopped(grant) {
		return multiregistry.ErrAttachment
	}
	r.mu.Lock()
	selection := r.workers[account]
	r.mu.Unlock()
	if selection == nil || stopped(selection.lease.Done()) {
		return multiregistry.ErrAttachment
	}
	return selection.selectPinned(ctx, s, grant)
}

func (r *FleetPublicationRuntime) admit(owner context.Context, worker fleetpubipc.WorkerIdentity) (fleetpubipc.NodeHandoffBinding, error) {
	ctx, cancel := context.WithTimeout(owner, 2*time.Second)
	defer cancel()
	key := nodegrant.Account{Name: worker.Name, UID: worker.UID, GID: worker.GID}
	byName, byUID, err := r.grants.nss(ctx, key)
	if err != nil || ctx.Err() != nil || byName != key || byUID != key {
		return fleetpubipc.NodeHandoffBinding{}, multiregistry.ErrAttachment
	}
	return fleetpubipc.NodeHandoffBinding{
		Receiver: &fleetpubipc.Receiver{},
		RegisterLease: func(lease *fleetpubipc.Lease) error {
			s, err := NewNodeSelection(r.grants, r.broker, worker, lease, r.gid)
			if err != nil {
				return err
			}
			r.mu.Lock()
			current := r.workers[key]
			if owner.Err() != nil || stopped(lease.Done()) ||
				(current != nil && !stopped(current.lease.Done())) ||
				(current == nil && len(r.workers) >= maxPublicationWorkers) {
				r.mu.Unlock()
				return multiregistry.ErrAttachment
			}
			r.workers[key] = s
			r.mu.Unlock()
			go func() {
				<-lease.Done()
				r.mu.Lock()
				if r.workers[key] == s {
					delete(r.workers, key)
				}
				r.mu.Unlock()
			}()
			return nil
		},
	}, nil
}
