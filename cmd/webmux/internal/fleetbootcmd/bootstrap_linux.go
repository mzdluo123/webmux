//go:build linux

// Package fleetbootcmd adapts only dedicated private supervisor child roles.
// Stock dispatch does not call these adapters.
package fleetbootcmd

import (
	"context"
	"io"
	"os"
	"strconv"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/internal/fleetbootstrap"
	"github.com/rainchan/webmux/multi/launcher"
)

// RunBrokerChild consumes the root broker's FD4. The exact FD3 sender was the
// root supervisor and the ordinary launcher independently validates FD3's
// socket kind, path and root/gateway ownership; no listener is opened here.
// This function is only valid as the startup entry of its own broker process.
func RunBrokerChild(supervisorPID int, args []string, stdout, stderr io.Writer) int {
	for _, arg := range args {
		if arg == "--supervise" {
			return 2
		}
	}
	control, err := fleetbootstrap.AdoptControl(supervisorPID, false)
	if err != nil {
		return 1
	}
	defer func() { _ = control.Close() }()

	// systemd passed its LISTEN_PID for the supervisor, not this child.
	// Rebind the metadata only after FD4's kernel identity has verified the
	// actual root parent; activationListener still validates the real FD3.
	if os.Setenv("LISTEN_PID", strconv.Itoa(os.Getpid())) != nil || os.Setenv("LISTEN_FDS", "1") != nil {
		return 1
	}
	defer func() {
		_ = os.Unsetenv("LISTEN_PID")
		_ = os.Unsetenv("LISTEN_FDS")
	}()
	return launcher.RunWithPublication(args, stdout, stderr, launcher.NodePublicationHandoff(control))
}

// RunNodeChild has no listener and accepts no network-supplied configuration.
// The pinned broker PID comes from the trusted live supervisor's private argv;
// FleetPublicationRuntime independently validates SCM_CREDENTIALS on each
// handoff and shuts all evidence/outbound WSS on control loss.
func RunNodeChild(ctx context.Context, supervisorPID int, brokerPID int32, cfg multigate.FleetNodeConfig, grants *multigate.NodeGrantTerminals) error {
	if ctx == nil || ctx.Err() != nil || brokerPID <= 1 ||
		int(brokerPID) == supervisorPID || int(brokerPID) == os.Getpid() {
		return fleetbootstrap.ErrUnavailable
	}
	control, err := fleetbootstrap.AdoptControl(supervisorPID, true)
	if err != nil {
		return err
	}
	node, err := multigate.NewFleetPublicationRuntime(cfg, grants)
	if err != nil {
		_ = control.Close()
		return err
	}
	return node.Run(ctx, control, brokerPID)
}
