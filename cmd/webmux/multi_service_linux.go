//go:build linux

package main

import (
	"io"

	gateway "github.com/rainchan/webmux/cmd/webmux/internal/multigate/command"
	launcher "github.com/rainchan/webmux/multi/launcher"
)

// Opt-in service commands do not alter the standalone command registry.
func multiServiceDispatch(args []string, stdout, stderr io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "multi-gateway":
		return gateway.Run(args[1:], stdout, stderr), true
	case "multi-launcher":
		return launcher.Run(args[1:], stdout, stderr), true
	default:
		return 0, false
	}
}
