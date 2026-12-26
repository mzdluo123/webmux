//go:build linux

package multiregistry

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/rainchan/webmux/internal/session"
)

// PrivateWorkerSelectionPath exists only on broker-inherited FD5 with FD6
// publication opted in; the ordinary worker never mounts it.
const PrivateWorkerSelectionPath = "/__webmux/node-select"

type WorkerSelection interface {
	TrackSelectedRun(*session.Session, string) error
	StopSelectedRun(string, string) error
}

type selectionLookup func(string) (*session.Session, error)

func ServePrivateWorkerWithSelection(ctx context.Context, listener *net.UnixListener, gatewayUID uint32, canonicalName string, m *session.Manager, selected WorkerSelection) error {
	if selected == nil {
		return ErrInvalid
	}
	return servePrivateWorker(ctx, listener, gatewayUID, canonicalName, m, selected)
}

func selectionRequest(r *http.Request, generation string) (terminal, run string, ok bool) {
	vetted, _ := r.Context().Value(privateWorkerPeer{}).(bool)
	if !vetted || r.Context().Err() != nil || r.Host != privateWorkerHost ||
		(r.Method != http.MethodPost && r.Method != http.MethodDelete) ||
		r.URL.IsAbs() || r.URL.Path != PrivateWorkerSelectionPath || r.URL.RawPath != "" ||
		r.URL.Fragment != "" || len(r.URL.RawQuery) > 512 || r.ContentLength != 0 ||
		(r.Body != nil && r.Body != http.NoBody) || len(r.TransferEncoding) != 0 {
		return "", "", false
	}
	for name := range r.Header {
		key := strings.ToLower(name)
		if key == "origin" || key == "cookie" || key == "authorization" || key == "referer" ||
			strings.HasPrefix(key, "sec-fetch-") {
			return "", "", false
		}
	}
	args, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(args) != 3 || len(args["worker"]) != 1 ||
		len(args["terminal"]) != 1 || len(args["run"]) != 1 ||
		!workerGeneration(generation) || args.Get("worker") != generation ||
		!cleanRef(args.Get("terminal")) || !cleanRef(args.Get("run")) {
		return "", "", false
	}
	return args.Get("terminal"), args.Get("run"), true
}

func privateWorkerSelection(w http.ResponseWriter, r *http.Request, generation string, lookup selectionLookup, emitter WorkerSelection, capacity chan struct{}) {
	w.Header().Set("Cache-Control", "no-store")
	id, run, ok := selectionRequest(r, generation)
	if !ok || emitter == nil || lookup == nil {
		http.NotFound(w, r)
		return
	}
	select {
	case capacity <- struct{}{}:
		defer func() { <-capacity }()
	default:
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodDelete {
		if emitter.StopSelectedRun(id, run) != nil {
			http.NotFound(w, r)
			return
		}
	} else {
		present, err := lookup(id)
		pin, live := present.PinLiveFleetRun()
		if err != nil || !live || pin.ID() != id || pin.Generation() != run ||
			r.Context().Err() != nil || emitter.TrackSelectedRun(present, run) != nil {
			http.NotFound(w, r)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
