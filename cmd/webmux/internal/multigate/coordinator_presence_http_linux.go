//go:build linux

package multigate

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

// FleetPresenceRoute is application-relative. The coordinator must strip its
// configured deployment prefix exactly once before dispatching to this route.
const FleetPresenceRoute = coordinatorMount + "/presence"

const fleetSnapshotLimit = 1 << 20

type fleetSubscriber func(*http.Request) (<-chan []multiregistry.FleetPresence, error)

// ServePresence is opt-in at a dedicated coordinator listener only. It does
// not install a default handler or authorize a terminal selection.
func (f *FleetCoordinator) ServePresence(w http.ResponseWriter, r *http.Request) {
	if f == nil {
		http.NotFound(w, r)
		return
	}
	serveFleetPresence(w, r, f.host, f.SubscribePresence)
}

func serveFleetPresence(w http.ResponseWriter, r *http.Request, host string, subscribe fleetSubscriber) {
	if r == nil || r.TLS == nil || r.Host != host || r.URL.Path != FleetPresenceRoute ||
		r.Method != http.MethodPost || r.URL.RawQuery != "" || r.URL.ForceQuery ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || subscribe == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store, no-transform")
	wire := http.NewResponseController(w)
	if err := wire.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		http.Error(w, "presence unavailable", http.StatusServiceUnavailable)
		return
	}
	defer func() { _ = wire.SetWriteDeadline(time.Time{}) }()

	events, err := subscribe(r)
	if err != nil || events == nil {
		http.Error(w, "presence unavailable", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")
	if _, err := w.Write([]byte(": connected\n\n")); err != nil {
		return
	}
	if err := wire.Flush(); err != nil {
		return
	}
	if err := wire.SetWriteDeadline(time.Time{}); err != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case snapshot, ok := <-events:
			if !ok {
				return
			}
			if snapshot == nil {
				snapshot = []multiregistry.FleetPresence{}
			}
			body, err := json.Marshal(snapshot)
			if err != nil || len(body) > fleetSnapshotLimit {
				return
			}
			if err := wire.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return
			}
			frame := make([]byte, 0, len(body)+32)
			frame = append(frame, "event: snapshot\ndata: "...)
			frame = append(frame, body...)
			frame = append(frame, '\n', '\n')
			if _, err := w.Write(frame); err != nil {
				return
			}
			if err := wire.Flush(); err != nil {
				return
			}
			if err := wire.SetWriteDeadline(time.Time{}); err != nil {
				return
			}
		}
	}
}
