//go:build linux

package launcher

import (
	"context"
	"net"
	"os"

	"github.com/rainchan/webmux/internal/fleetpubipc"
)

// NodePublicationHandoff connects the optional launcher branch to its
// supervisor-inherited, private control endpoint; it opens no socket itself.
func NodePublicationHandoff(control *net.UnixConn) PublicationHandoff {
	return func(life context.Context, worker PublicationWorker, borrowed *os.File) error {
		return fleetpubipc.SendNodeHandoff(life, control, fleetpubipc.WorkerIdentity{
			Name: worker.Name, UID: worker.UID, GID: worker.GID, Generation: worker.Generation,
		}, borrowed)
	}
}
