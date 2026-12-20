//go:build linux

package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/rainchan/webmux/cmd/webmux/internal/fleetcoordinatorcmd"
	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
)

func fleetCoordinatorDispatch(args []string, stderr io.Writer) (int, bool) {
	if len(args) == 0 || args[0] != "fleet-coordinator" {
		return 0, false
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	browser := func(f *multigate.FleetCoordinator) multigate.FleetCoordinatorBrowser {
		return multigate.FleetCoordinatorBrowser{Page: f.StatusPage(), Presence: http.HandlerFunc(f.ServePresence)}
	}
	return fleetcoordinatorcmd.Run(ctx, args[1:], stderr, browser), true
}
