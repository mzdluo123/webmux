//go:build linux

package multigate

import (
	"context"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
	"github.com/rainchan/webmux/internal/session"
)

// LocalFleetPublisher can be retained only by the trusted local composition.
// worker, owner and workerLife must be pinned by its local broker at worker
// creation; never deserialize them from an attach, proxy or browser request.
type LocalFleetPublisher struct {
	grants *NodeGrantTerminals
	worker string
	owner  nodegrant.Account
	life   context.Context
}

func NewLocalFleetPublisher(enabled bool, grants *NodeGrantTerminals, workerGeneration string, owner nodegrant.Account, workerLife context.Context) (*LocalFleetPublisher, error) {
	if !enabled || grants == nil || workerLife == nil || workerLife.Err() != nil || !validGeneration(workerGeneration) || !validUser(owner.Name) || owner.UID == 0 || owner.GID == 0 || owner.UID == ^uint32(0) || owner.GID == ^uint32(0) {
		return nil, multiregistry.ErrInvalid
	}
	return &LocalFleetPublisher{grants: grants, worker: workerGeneration, owner: owner, life: workerLife}, nil
}

// PublishExisting exposes explicit local operator-driven publication only.
// The call takes a manager-owned Session, never a caller's generation or PID;
// stock session creation and network endpoints have no edge to this method.
func (p *LocalFleetPublisher) PublishExisting(ctx context.Context, grantID string, existing *session.Session) (func(), error) {
	if p == nil || ctx == nil || ctx.Err() != nil || p.life.Err() != nil {
		return nil, multiregistry.ErrAttachment
	}
	pin, ok := existing.PinLiveFleetRun()
	if !ok {
		return nil, multiregistry.ErrAttachment
	}
	return p.grants.publish(ctx, grantID, pin.ID(), p.worker, pin.Generation(), p.owner, p.life, pin.Done())
}
