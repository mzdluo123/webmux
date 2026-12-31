package clicmd

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

// What the server does with one connection before ending it.
const (
	eventsRefuse   = "refuse"   // no WebSocket upgrade
	eventsDrop     = "drop"     // accept, then close without an event
	eventsSnapshot = "snapshot" // deliver a snapshot, then close
	eventsFiltered = "filtered" // deliver only an event --session hides
	eventsHold     = "hold"     // deliver a snapshot and stay connected
)

// The reconnect limit counts consecutive connections without an event.
func TestEventsReconnectLimit(t *testing.T) {
	repeat := func(n int, step string) []string {
		steps := make([]string, n)
		for i := range steps {
			steps[i] = step
		}
		return steps
	}
	for _, tc := range []struct {
		name string
		args []string
		// steps script the connections in order; the last one repeats.
		steps []string
		// cancelAfter interrupts the command; 0 lets it end by itself.
		cancelAfter time.Duration
		wantCode    int
		wantDials   int
		wantLines   int
		wantElapsed time.Duration
	}{
		{
			name: "healthy reconnects never use up the limit", steps: append(repeat(20, eventsSnapshot), eventsHold),
			cancelAfter: time.Hour, wantCode: contract.ExitOK, wantDials: 21, wantLines: 21, wantElapsed: time.Hour,
		},
		{
			name: "events hidden by --session prove the connection", args: []string{"--session", "abcd2345"},
			steps:       append(repeat(20, eventsFiltered), eventsHold),
			cancelAfter: time.Hour, wantCode: contract.ExitOK, wantDials: 21, wantLines: 1, wantElapsed: time.Hour,
		},
		{
			name: "failing from the start", steps: []string{eventsRefuse},
			wantCode: contract.ExitError, wantDials: 6, wantElapsed: 5 * time.Second,
		},
		{
			name: "accepting without events is a failure", steps: []string{eventsDrop},
			wantCode: contract.ExitError, wantDials: 6, wantElapsed: 5 * time.Second,
		},
		{
			name: "an event restores the full limit", steps: append(repeat(5, eventsDrop), eventsSnapshot, eventsRefuse),
			wantCode: contract.ExitError, wantDials: 11, wantLines: 1, wantElapsed: 10 * time.Second,
		},
		{
			name: "cancelled while waiting to reconnect", steps: []string{eventsRefuse},
			cancelAfter: 2500 * time.Millisecond, wantCode: contract.ExitOK, wantDials: 3, wantElapsed: 2500 * time.Millisecond,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dials := 0
				server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					step := tc.steps[min(dials, len(tc.steps)-1)]
					dials++
					if step == eventsRefuse {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{localclient.WSProtocol}})
					if err != nil {
						t.Error(err)
						return
					}
					defer func() { _ = conn.CloseNow() }()
					event := `{"type":"snapshot","sessions":[]}`
					switch step {
					case eventsDrop:
						return
					case eventsFiltered:
						event = `{"type":"removed","id":"other234"}`
					}
					if err := conn.Write(r.Context(), websocket.MessageText, []byte(event)); err != nil {
						t.Error(err)
					}
					if step == eventsHold {
						_, _, _ = conn.Read(r.Context())
					}
				}))
				client := localclient.New(nil)
				client.HTTP = server.Client()

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.cancelAfter > 0 {
					time.AfterFunc(tc.cancelAfter, cancel)
				}
				var stdout, stderr bytes.Buffer
				e := Env{Stdout: &stdout, Stderr: &stderr, Connect: func() (*localclient.Client, error) { return client, nil }}
				start := time.Now()
				code, _ := e.Dispatch(ctx, Commands(), append([]string{"events"}, tc.args...))
				elapsed := time.Since(start)
				if code != tc.wantCode || dials != tc.wantDials || elapsed != tc.wantElapsed {
					t.Errorf("exit %d after %d connections in %v, want %d after %d in %v; stderr %q",
						code, dials, elapsed, tc.wantCode, tc.wantDials, tc.wantElapsed, stderr.String())
				}
				if lines := strings.Count(stdout.String(), "\n"); lines != tc.wantLines {
					t.Errorf("printed %d events, want %d", lines, tc.wantLines)
				}
				if failed := stderr.Len() > 0; failed != (tc.wantCode != contract.ExitOK) {
					t.Errorf("exit %d with stderr %q", code, stderr.String())
				}
			})
		})
	}
}
