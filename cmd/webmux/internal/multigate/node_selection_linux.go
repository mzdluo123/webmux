//go:build linux

package multigate

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
	"github.com/rainchan/webmux/internal/fleetlocal"
	"github.com/rainchan/webmux/internal/fleetpubipc"
)

const nodeSelectionDeadline = 6 * time.Second

// NodeSelection consumes the one node-owned FD6 lease. The constructor belongs
// only to the admitted broker-identity registration callback, never HTTP.
type NodeSelection struct {
	grants *NodeGrantTerminals
	worker fleetpubipc.WorkerIdentity
	lease  *fleetpubipc.Lease
	busy   chan struct{}
	check  func(context.Context, multiregistry.DataSpec, User, string) (string, error)
	post   func(context.Context, string, string, string, string) error
}

func NewNodeSelection(grants *NodeGrantTerminals, broker *NodeBrokerLookup, worker fleetpubipc.WorkerIdentity, lease *fleetpubipc.Lease, gatewayGID uint32) (*NodeSelection, error) {
	if grants == nil || broker == nil || grants.node != broker.node || broker.dir != fleetlocal.OrdinaryDir ||
		lease == nil || lease.Generation() != worker.Generation || !validGeneration(worker.Generation) ||
		!validUser(worker.Name) || worker.UID == 0 || worker.GID == 0 || gatewayGID == 0 {
		return nil, multiregistry.ErrInvalid
	}
	return &NodeSelection{
		grants: grants, worker: worker, lease: lease, busy: make(chan struct{}, 1),
		check: broker.checkSelectionWorker, post: nodeSelectionPost(gatewayGID),
	}, nil
}

// Select is a distinct local control operation, not an ordinary attach or
// reconnect. The caller supplies the coordinator-admitted DataSpec only.
func (n *NodeSelection) Select(ctx context.Context, s multiregistry.DataSpec) error {
	return n.selectPinned(ctx, s, nil)
}

func (n *NodeSelection) selectPinned(ctx context.Context, s multiregistry.DataSpec, expectedGrant <-chan struct{}) error {
	if n == nil || ctx == nil || ctx.Err() != nil || s.Worker != n.grants.node ||
		!multiregistry.ValidSourceIP(s.SourceIP) || !safeNodeRef(s.Principal) ||
		!safeNodeRef(s.Terminal) || !safeNodeRef(s.RunGeneration) {
		return multiregistry.ErrAttachment
	}
	select {
	case n.busy <- struct{}{}:
		defer func() { <-n.busy }()
	default:
		return multiregistry.ErrAttachment
	}
	op, cancel := context.WithTimeout(ctx, nodeSelectionDeadline)
	defer cancel()
	ticket, account, err := n.grants.inventory.Check(op, s.Worker, s.Principal, n.grants.nss)
	want := nodegrant.Account{Name: n.worker.Name, UID: n.worker.UID, GID: n.worker.GID}
	if err != nil || account != want {
		return multiregistry.ErrAttachment
	}
	grant, err := n.grants.inventory.Register(ticket)
	if err != nil || (expectedGrant != nil && grant != expectedGrant) || stopped(grant) || stopped(n.lease.Done()) {
		return multiregistry.ErrAttachment
	}
	owner := User{Name: account.Name, UID: account.UID, GID: account.GID}
	generation := n.worker.Generation
	path, err := n.check(op, s, owner, generation)
	if err != nil || stopped(grant) || stopped(n.lease.Done()) {
		return multiregistry.ErrAttachment
	}
	// Allow idempotent local selection only after the existing policy and
	// current native worker have been freshly checked, never from FD6 alone.
	if current, e := n.grants.Policy(op, s.Principal, s.Terminal); e == nil {
		if current.Owner == owner && current.WorkerGeneration == generation && current.RunGeneration == s.RunGeneration && current.Lifetime.Err() == nil {
			return nil
		}
		return multiregistry.ErrAttachment
	}
	for _, e := range n.lease.Snapshot() {
		if e.Terminal == s.Terminal {
			return multiregistry.ErrAttachment
		}
	}
	if op.Err() != nil || stopped(grant) || n.post(op, path, generation, s.Terminal, s.RunGeneration) != nil {
		return multiregistry.ErrAttachment
	}
	for op.Err() == nil && !stopped(grant) && !stopped(n.lease.Done()) {
		for _, e := range n.lease.Snapshot() {
			if e.Terminal != s.Terminal {
				continue
			}
			if e.Generation != generation || e.Run != s.RunGeneration || e.Context.Err() != nil {
				return multiregistry.ErrAttachment
			}
			recheck, err := n.check(op, s, owner, generation)
			if err != nil || recheck != path || stopped(grant) {
				return multiregistry.ErrAttachment
			}
			_, err = n.grants.publishPinned(op, s.Principal, s.Terminal, generation, s.RunGeneration, account, e.Context, e.Context.Done(), grant)
			return err
		}
		select {
		case <-op.Done():
		case <-grant:
		case <-n.lease.Done():
		case <-n.lease.Changes():
		}
	}
	return multiregistry.ErrAttachment
}

func stopped(ch <-chan struct{}) bool {
	if ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (n *NodeBrokerLookup) checkSelectionWorker(ctx context.Context, s multiregistry.DataSpec, u User, generation string) (string, error) {
	r, err := n.launcher.Call(ctx, LaunchRequest{Op: "status", UID: u.UID, Username: u.Name, Generation: generation, RemoteAddr: s.SourceIP.String()})
	path := filepath.Join(n.dir, strconv.FormatUint(uint64(u.UID), 10)+"-"+generation+".sock")
	if err != nil || ctx.Err() != nil || !r.OK || r.UID != u.UID || r.GID != u.GID || r.Username != u.Name || r.Generation != generation || r.WorkerSocket != path {
		return "", multiregistry.ErrAttachment
	}
	private, err := fleetlocal.PairPath(path, u.UID)
	if err != nil {
		return "", multiregistry.ErrAttachment
	}
	return private, nil
}

func nodeSelectionPost(gid uint32) func(context.Context, string, string, string, string) error {
	return func(ctx context.Context, path, generation, terminal, run string) error {
		if !protectedNodeWorkers() || fleetlocal.CheckDirectory(gid) != nil || fleetlocal.CheckSocketPath(path, gid) != nil {
			return multiregistry.ErrAttachment
		}
		tr := &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if network != "tcp" || address != nodeAttachHost+":80" {
					return nil, multiregistry.ErrAttachment
				}
				return unixDial(ctx, path, 0)
			},
			DisableKeepAlives: true, DisableCompression: true, ResponseHeaderTimeout: nodeSelectionDeadline, MaxResponseHeaderBytes: 8192,
		}
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		query := url.Values{"worker": {generation}, "terminal": {terminal}, "run": {run}}
		u := url.URL{Scheme: "http", Host: nodeAttachHost, Path: multiregistry.PrivateWorkerSelectionPath, RawQuery: query.Encode()}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
		if err != nil {
			return multiregistry.ErrAttachment
		}
		res, err := client.Do(req)
		if err != nil {
			return multiregistry.ErrAttachment
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusNoContent {
			return multiregistry.ErrAttachment
		}
		return nil
	}
}
