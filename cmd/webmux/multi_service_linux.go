//go:build linux

package main

import (
	"io"

	"github.com/rainchan/webmux/cmd/webmux/internal/fleetbootcmd"

	gateway "github.com/rainchan/webmux/cmd/webmux/internal/multigate/command"
	launcher "github.com/rainchan/webmux/multi/launcher"
)

// Opt-in service commands do not alter the standalone command registry.
func multiServiceDispatch(args []string, stdout, stderr io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "fleet-node":
		if code, handled := clusterNodeDispatch(args, stdout, stderr); handled {
			return code, true
		}
		fallthrough
	case "fleet-internal-broker", "fleet-internal-node":
		return fleetbootcmd.Dispatch(args, stdout, stderr), true
	case "multi-gateway":
		return gateway.Run(args[1:], stdout, stderr), true
	case "multi-launcher":
		return launcher.Run(args[1:], stdout, stderr), true
	default:
		return 0, false
	}
}
