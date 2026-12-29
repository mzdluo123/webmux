//go:build linux

package main

import (
	"context"
	"net"
	"net/url"
	"os"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/fleetpubipc"
	"github.com/rainchan/webmux/internal/session"
)

func init() {
	workerScrollbackBytes = multiWorkerScrollbackBytes
	workerTerminalLimit = multiWorkerTerminalLimit
}

func serveWorker(parent context.Context, listener net.Listener, publicURL *url.URL, stateDir string, private *net.UnixListener, gatewayUID uint32, publication *fleetpubipc.Emitter) error {
	var startPrivate func(context.Context, *session.Manager) <-chan struct{}
	if private != nil {
		startPrivate = func(ctx context.Context, m *session.Manager) <-chan struct{} {
			done := make(chan struct{})
			// The private listener has already been validated. Use this worker's
			// existing manager and lifetime, never a new session or a public route.
			go func() {
				defer close(done)
				// Only the lifetime is shared; report a generic failure on unexpected exit.
				if publication == nil {
					_ = multiregistry.ServePrivateWorker(ctx, private, gatewayUID, os.Getenv("USER"), m)
					return
				}
				_ = multiregistry.ServePrivateWorkerWithSelection(ctx, private, gatewayUID, os.Getenv("USER"), m, publication)
			}()
			return done
		}
	}
	return serveWorkerCommon(parent, listener, publicURL, stateDir, startPrivate)
}
