//go:build linux

package launcher

import (
	"context"
	"os"
	"os/exec"

	"github.com/rainchan/webmux/internal/fleetpubipc"
)

// PublicationWorker comes only from an authoritative broker launch. It
// deliberately excludes secrets, HOME, groups and any caller-selected path.
type PublicationWorker struct {
	Name       string
	UID, GID   uint32
	Generation string
}

// PublicationHandoff is injected by a trusted local supervisor, not clients.
// It must synchronously register without blocking on network or worker I/O,
// honor life and EOF as generation revocation, and not close the borrowed
// broker-owned descriptor. No descriptor IPC or node grants are added here.
type PublicationHandoff func(life context.Context, worker PublicationWorker, borrowed *os.File) error

func startPublicationSupervisor(pair *fleetpubipc.Pair, cmd *exec.Cmd) error {
	if pair == nil {
		return cmd.Start()
	}
	if len(cmd.ExtraFiles) != fleetpubipc.ChildFD-3 {
		return fleetpubipc.ErrUnavailable
	}
	return pair.StartChild(func(f *os.File) error {
		cmd.ExtraFiles = append(cmd.ExtraFiles, f)
		return cmd.Start()
	})
}
