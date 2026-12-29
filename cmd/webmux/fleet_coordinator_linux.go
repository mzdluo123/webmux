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
	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/web"
)

func fleetCoordinatorDispatch(args []string, stderr io.Writer) (int, bool) {
	if len(args) == 0 || args[0] != "fleet-coordinator" {
		return 0, false
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	browser := func(f *multigate.FleetCoordinator) multigate.FleetCoordinatorBrowser {
		routes := multigate.FleetCoordinatorBrowser{Page: f.StatusPage(), Presence: http.HandlerFunc(f.ServePresence)}
		if f.HasBrowserAssignments() {
			if assets, err := f.BrowserTerminalAssets(web.Assets()); err == nil {
				routes.Frontend = http.HandlerFunc(api.ServeFrontend)
				routes.Attach = f.BrowserAttachment()
				routes.Assignments = http.HandlerFunc(f.ServeBrowserAssignments)
				routes.TerminalAssets = assets
			}
		}
		return routes
	}
	return fleetcoordinatorcmd.Run(ctx, args[1:], stderr, browser), true
}
