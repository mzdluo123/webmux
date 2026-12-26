package multiregistry

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSelectionIsExplicitOverAuthenticatedWSS(t *testing.T) {
	for _, configured := range []bool{false, true} {
		secret, digest := dataCred('S')
		fleet, err := NewPrivateFleet("/lab", []Enrollment{{Worker: Worker{ID: "alpha", Label: "Test A"}, ControlDigest: digest}})
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewTLSServer(fleet)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		base := "wss" + strings.TrimPrefix(srv.URL, "https") + "/lab"
		w := WorkerControl{URL: base + controlRoute, ID: "alpha", Credential: secret}
		var selected, attached atomic.Int32
		var selectNode func(context.Context, DataSpec) error
		if configured {
			selectNode = func(_ context.Context, s DataSpec) error {
				if s.Operation != selectExistingOperation || s.Worker != "alpha" || s.Principal != "grant-a" ||
					s.Terminal != "tty-a" || s.RunGeneration != "run-a" || s.Offset != 0 || s.SourceIP != netip.MustParseAddr("192.0.2.42") {
					return ErrAttachment
				}
				selected.Add(1)
				return nil
			}
		}
		done := make(chan error, 1)
		go func() {
			done <- w.runDataMode(ctx, srv.Client(), base+nodeDataRoute, func(ctx context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
				if s.Operation != "" {
					return nil, ErrAttachment
				}
				attached.Add(1)
				return func(c context.Context, _ *websocket.Conn) error { <-c.Done(); return c.Err() }, nil
			}, selectNode)
		}()
		func() {
			defer func() { cancel(); <-done; srv.Close() }()
			for len(fleet.control.LiveWorkers()) != 1 {
				select {
				case <-fleet.control.Changes():
				case <-ctx.Done():
					t.Fatal("worker not registered")
				}
			}
			req := AttachmentRequest{Node: "alpha", Terminal: "tty-a"}
			resolve := func(context.Context, AttachmentRequest) (ExistingAccess, error) {
				return ExistingAccess{Session: "verified-session", Lifetime: ctx, SourceIP: netip.MustParseAddr("192.0.2.42"),
					Binding: TerminalBinding{Worker: "alpha", Principal: "grant-a", Terminal: "tty-a", RunGeneration: "run-a"}}, nil
			}
			wrong := req
			wrong.Terminal = "other"
			if err := fleet.SelectExisting(ctx, wrong, resolve); !errors.Is(err, ErrAttachment) {
				t.Fatalf("unexpected mismatched target: %v", err)
			}
			err := fleet.SelectExisting(ctx, req, resolve)
			if configured && (err != nil || selected.Load() != 1) || !configured && (err == nil || selected.Load() != 0) || attached.Load() != 0 {
				t.Fatalf("wrong operation dispatch: configured=%v selected=%d attached=%d err=%v", configured, selected.Load(), attached.Load(), err)
			}
			conn, err := fleet.AttachExisting(ctx, req, resolve)
			if err != nil || attached.Load() != 1 {
				t.Fatalf("ordinary attach changed: %v", err)
			}
			conn.Close()
			if configured && selected.Load() != 1 {
				t.Fatal("ordinary attachment changed publication")
			}
		}()
	}
}
