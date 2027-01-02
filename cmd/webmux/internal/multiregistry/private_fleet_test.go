package multiregistry

import (
	"bytes"
	"context"
	"errors"
	"github.com/coder/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPrivateFleetMount(t *testing.T) {
	for _, prefix := range []string{"", "/lab/remote"} {
		t.Run(prefix, func(t *testing.T) {
			secret, digest := dataCred('R')
			fleet, err := NewPrivateFleet(prefix, []Enrollment{{Worker: Worker{ID: "alpha", Label: "Lab A"}, ControlDigest: digest}})
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewTLSServer(fleet)
			defer srv.Close()
			for _, resource := range []string{"/", "/__webmux/login", prefix + "/__webmux/fleet/browser", prefix + controlRoute + "?ignore=1", prefix + nodeDataRoute + "/"} {
				r, e := srv.Client().Get(srv.URL + resource)
				if e != nil {
					t.Fatal(e)
				}
				_ = r.Body.Close()
				if r.StatusCode != 404 {
					t.Fatalf("unexpected route %s status %d", resource, r.StatusCode)
				}
			}
			for _, resource := range []string{prefix + controlRoute, prefix + nodeDataRoute} {
				r, e := srv.Client().Get(srv.URL + resource)
				if e != nil {
					t.Fatal(e)
				}
				_ = r.Body.Close()
				if r.StatusCode == http.StatusOK || r.StatusCode == http.StatusSwitchingProtocols || r.StatusCode == 404 {
					t.Fatalf("missing private auth boundary %s status %d", resource, r.StatusCode)
				}
			}
			ctr := "wss" + strings.TrimPrefix(srv.URL, "https") + prefix + controlRoute
			data := "wss" + strings.TrimPrefix(srv.URL, "https") + prefix + nodeDataRoute
			runner := WorkerControl{URL: ctr, ID: "alpha", Credential: secret}
			ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
			called := make(chan DataSpec, 1)
			done := make(chan error, 1)
			go func() {
				done <- runner.runData(ctx, srv.Client(), data, func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
					called <- s
					if s.Principal != "pinned-subject" || s.RunGeneration != "bound-generation" || s.Worker != "alpha" || s.Terminal != "bound-pty" {
						return nil, ErrAttachment
					}
					return func(c context.Context, _ *websocket.Conn) error { <-c.Done(); return c.Err() }, nil
				})
			}()
			defer func() { stop(); <-done }()
			until := ctx.Done()
			for len(fleet.control.LiveWorkers()) != 1 {
				select {
				case <-fleet.control.Changes():
				case <-until:
					t.Fatal("worker not registered")
				}
			}
			selected := AttachmentRequest{Node: "alpha", Terminal: "bound-pty", Offset: 12}
			if _, e := fleet.AttachExisting(ctx, selected, nil); !errors.Is(e, ErrAttachment) {
				t.Fatalf("missing authenticated data: %v", e)
			}
			login, cancelLogin := context.WithCancel(ctx)
			defer cancelLogin()
			resolver := func(_ context.Context, _ AttachmentRequest) (ExistingAccess, error) {
				return ExistingAccess{SourceIP: netip.MustParseAddr("192.0.2.40"), Session: "gateway-only-id", Lifetime: login, Binding: TerminalBinding{Worker: "alpha", Principal: "pinned-subject", Terminal: "bound-pty", RunGeneration: "bound-generation"}}, nil
			}
			deny := selected
			deny.Node = "beta"
			if _, e := fleet.AttachExisting(ctx, deny, resolver); !errors.Is(e, ErrAttachment) {
				t.Fatalf("mismatched target: %v", e)
			}
			deny = selected
			deny.Terminal = "different"
			if _, e := fleet.AttachExisting(ctx, deny, resolver); !errors.Is(e, ErrAttachment) {
				t.Fatalf("mismatched terminal: %v", e)
			}
			for _, invalid := range []netip.Addr{{}, netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::ffff:192.0.2.40")} {
				unaudited := func(c context.Context, r AttachmentRequest) (ExistingAccess, error) {
					access, e := resolver(c, r)
					access.SourceIP = invalid
					return access, e
				}
				if _, e := fleet.AttachExisting(ctx, selected, unaudited); !errors.Is(e, ErrAttachment) {
					t.Fatalf("invalid source reached attachment: %v", e)
				}
			}
			conn, e := fleet.AttachExisting(ctx, selected, resolver)
			if e != nil {
				t.Fatal(e)
			}
			defer conn.Close()
			select {
			case s := <-called:
				if s.Offset != 12 || s.SourceIP != netip.MustParseAddr("192.0.2.40") {
					t.Fatalf("wrong typed source/offset: %s/%d", s.SourceIP, s.Offset)
				}
			case <-ctx.Done():
				t.Fatal("missing fresh node authorization")
			}
			cancelLogin()
			deadline, finish := context.WithTimeout(ctx, time.Second)
			defer finish()
			if _, _, e = conn.WS.Read(deadline); e == nil || errors.Is(e, context.DeadlineExceeded) {
				t.Fatalf("session cancellation didn't close private attachment: %v", e)
			}
			if _, e = fleet.AttachExisting(ctx, selected, resolver); !errors.Is(e, ErrAttachment) {
				t.Fatalf("closed session accepted: %v", e)
			}
		})
	}
}

func TestWorkspaceDataChannel(t *testing.T) {
	secret, digest := dataCred('W')
	fleet, err := NewPrivateFleet("/lab", []Enrollment{{Worker: Worker{ID: "router", Label: "Router"}, ControlDigest: digest}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(fleet)
	defer srv.Close()
	ctl, data, err := PrivateNodeEndpoints(srv.URL, "/lab", "router", secret)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- ctl.runData(ctx, srv.Client(), data, func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			if s.Operation != WorkspaceOperation || s.Principal != "admin" || s.Terminal != "" || s.Offset != 0 {
				return nil, ErrAttachment
			}
			return func(ctx context.Context, ws *websocket.Conn) error {
				c := websocket.NetConn(ctx, ws, websocket.MessageBinary)
				_, err := io.Copy(c, c)
				return err
			}, nil
		})
	}()
	defer func() { cancel(); <-done }()
	for len(fleet.control.LiveWorkers()) == 0 {
		select {
		case <-fleet.control.Changes():
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	life, revoke := context.WithCancel(ctx)
	defer revoke()
	access := ExistingAccess{Session: "browser", Lifetime: life, Binding: TerminalBinding{Worker: "router", Principal: "admin"}, SourceIP: netip.MustParseAddr("192.0.2.4")}
	conn, err := fleet.OpenWorkspace(ctx, access)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	stream := websocket.NetConn(ctx, conn.WS, websocket.MessageBinary)
	payload := bytes.Repeat([]byte("workspace"), 32768)
	if _, err := stream.Write(payload); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(stream, got); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("stream mismatch: %v", err)
	}
	revoke()
	if _, err := stream.Read(got); err == nil || ctx.Err() != nil {
		t.Fatalf("stream remained open: %v", err)
	}
	if _, err := fleet.OpenWorkspace(ctx, access); err == nil {
		t.Fatal("revoked grant reopened")
	}
}
