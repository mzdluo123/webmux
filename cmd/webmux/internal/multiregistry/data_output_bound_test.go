package multiregistry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/contract"
)

func TestWorkerDataReservationsBoundAuthenticatedStreams(t *testing.T) {
	d := &DataEndpoint{byNode: make(map[string]int)}
	var slots []func()
	for i := 0; i < activeWorkerDataLimit; i++ {
		node := "a"
		if i >= MaxPendingPerWorker {
			node = "b"
		}
		release, ok := d.reserveWorkerData(node)
		if !ok {
			t.Fatal("valid reservation refused", i)
		}
		slots = append(slots, release)
		if i == MaxPendingPerWorker-1 {
			if _, ok := d.reserveWorkerData("a"); ok {
				t.Fatal("per-node bound not enforced")
			}
		}
	}
	if _, ok := d.reserveWorkerData("c"); ok {
		t.Fatal("aggregate bound not enforced")
	}
	slots[0]()
	slots[0]()
	newSlot, ok := d.reserveWorkerData("c")
	if !ok {
		t.Fatal("released reservation not reusable")
	}
	newSlot()
	for _, release := range slots {
		release()
	}
	if d.active != 0 || len(d.byNode) != 0 {
		t.Fatal("active connection accounting leaked")
	}
}

func TestAuthenticatedCoordinatorReceivesMaximumReplayAndRejectsOverLimit(t *testing.T) {
	secret, digest := dataCred('C')
	control, err := NewEndpoint([]Enrollment{{Worker: Worker{ID: "worker", Label: "Fixture"}, ControlDigest: digest}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := NewDataEndpoint(control)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/control", control)
	mux.Handle("/data", data)
	ts := httptest.NewTLSServer(mux)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	workerDone := make(chan error, 1)
	target := "wss" + strings.TrimPrefix(ts.URL, "https")
	w := WorkerControl{URL: target + "/control", ID: "worker", Credential: secret}
	go func() {
		workerDone <- w.runData(ctx, ts.Client(), target+"/data", func(_ context.Context, spec DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			return func(ctx context.Context, conn *websocket.Conn) error {
				if spec.Offset == 0 {
					p := contract.Frame(contract.FramePosition, []byte("{\"generation\":\"run\",\"mode\":\"reset\",\"start\":0,\"end\":2097152,\"truncated\":false}"))
					if err := conn.Write(ctx, websocket.MessageBinary, p); err != nil {
						return err
					}
				}
				data := make([]byte, TerminalOutputFrameLimit+int(spec.Offset))
				data[0], data[len(data)-1] = contract.FrameSnapshot, 'Z'
				if err := conn.Write(ctx, websocket.MessageBinary, data); err != nil {
					return err
				}
				return conn.Write(ctx, websocket.MessageBinary, []byte{contract.FrameOutput, 'L'})
			}, nil
		})
	}()
	defer func() { cancel(); <-workerDone }()
	for len(control.LiveWorkers()) == 0 {
		select {
		case <-control.Changes():
		case <-ctx.Done():
			t.Fatal("fixture worker never authenticated")
		}
	}
	spec := DataSpec{Worker: "worker", Principal: "principal", Terminal: "terminal", RunGeneration: "run", SourceIP: netip.MustParseAddr("192.0.2.33")}
	a, err := data.Open(ctx, "session", spec)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	kind, payload, err := a.WS.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || len(payload) < 2 || payload[0] != contract.FramePosition {
		t.Fatal("position was not received before replay", err)
	}
	kind, payload, err = a.WS.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || len(payload) != TerminalOutputFrameLimit ||
		payload[0] != contract.FrameSnapshot || payload[len(payload)-1] != 'Z' {
		t.Fatal("exact 2 MiB snapshot was not delivered as one frame", err)
	}
	_, payload, err = a.WS.Read(ctx)
	if err != nil || len(payload) != 2 || payload[0] != contract.FrameOutput || payload[1] != 'L' {
		t.Fatal("later live bytes did not follow snapshot", err)
	}
	a.Close()
	spec.Offset = 1
	b, err := data.Open(ctx, "session", spec)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	_, _, err = b.WS.Read(ctx)
	if err == nil || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatal("oversized authenticated node frame did not get rejected promptly", err)
	}
}
