//go:build linux

package multigate

import (
	"context"
	"time"

	"github.com/coder/websocket"
)

const fleetBrowserHeartbeatInterval = 20 * time.Second

type fleetBrowserHeartbeatWire interface {
	nodeTerminalWire
	Ping(context.Context) error
}

// WebSocket PING/PONG reclaims a server-side attachment after an unresponsive
// client or proxy. Browsers reply to PING without exposing it to JavaScript;
// send an independent tiny typed notification after a successful round trip
// so the UI can also detect a blackhole where no Close frame can reach it.
func serveFleetBrowserHeartbeat(ctx context.Context, conn fleetBrowserHeartbeatWire, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check, cancel := context.WithTimeout(ctx, fleetBrowserIO)
			err := conn.Ping(check)
			if err == nil {
				err = conn.Write(check, websocket.MessageText, []byte("{\"heartbeat\":true}"))
			}
			cancel()
			if err != nil {
				return
			}
		}
	}
}
