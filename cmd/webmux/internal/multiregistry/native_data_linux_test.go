//go:build linux

package multiregistry

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
)

func TestNativeTerminalSurvivesLostWSS(t *testing.T) {
	const prefix = "/lab/remote"
	secret, digest := dataCred('Z')
	c, e := NewEndpoint([]Enrollment{{Worker: Worker{ID: "a", Label: "native A"}, ControlDigest: digest}})
	if e != nil {
		t.Fatal(e)
	}
	d, e := NewDataEndpoint(c)
	if e != nil {
		t.Fatal(e)
	}
	routes := http.NewServeMux()
	routes.Handle(prefix+"/control", c)
	routes.Handle(prefix+"/data", d)
	server := httptest.NewTLSServer(routes)
	t.Cleanup(server.Close)
	proxy := newLocalFaultProxy(t, netip.MustParseAddrPort(server.Listener.Addr().String()))
	client := server.Client()
	URL := "wss://" + proxy.Addr() + prefix
	w := WorkerControl{URL: URL + "/control", ID: "a", Credential: secret}
	m := session.NewManager(session.Options{DefaultCwd: t.TempDir(), ScrollbackBytes: 64 << 10, PTYBackend: "inproc", MaxSessions: 1})
	tty, e := m.Create(session.CreateInput{Cmd: []string{"/bin/sh", "-c", "stty -echo; printf 'READY\n'; while IFS= read -r l; do printf 'MARK:%s\n' \"$l\"; done"}})
	if e != nil {
		t.Fatal(e)
	}
	info := tty.Info()
	t.Cleanup(func() { _ = m.Close(info.ID) })
	binding := TerminalBinding{Worker: "a", Principal: "alice", Terminal: info.ID, RunGeneration: info.Generation}
	resume, e := NewNativeTerminalResume(binding)
	if e != nil {
		t.Fatal(e)
	}
	prepare := PrepareNativeData(func(s DataSpec) (*NativeTerminalResume, ResolveOwner, error) {
		if s.Principal != "alice" {
			return nil, nil, ErrAttachment
		}
		return resume, func(_ context.Context, b TerminalBinding) (*session.Manager, error) {
			if b != binding {
				return nil, ErrAttachment
			}
			return m, nil
		}, nil
	})
	ctx, stop := context.WithTimeout(context.Background(), 65*time.Second)
	defer stop()
	end := make(chan error, 1)
	go func() { end <- w.runData(ctx, client, URL+"/data", prepare) }()
	defer func() { stop(); <-end }()
	seen := func(n int, timeout time.Duration) {
		t.Helper()
		until, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		for len(c.LiveWorkers()) != n {
			select {
			case <-c.Changes():
			case <-until.Done():
				t.Fatalf("worker count did not become %d", n)
			}
		}
	}
	readUntil := func(attach *DataConn, marker string) []byte {
		t.Helper()
		until, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var out []byte
		for !bytes.Contains(out, []byte(marker)) {
			kind, b, e := attach.WS.Read(until)
			if e != nil {
				t.Fatalf("terminal read: %v %q", e, out)
			}
			if kind == websocket.MessageBinary && len(b) > 1 && b[0] == contract.FrameOutput {
				out = append(out, b[1:]...)
			}
		}
		return out
	}
	seen(1, 5*time.Second)
	first, e := d.Open(ctx, "source-session", DataSpec{SourceIP: netip.MustParseAddr("192.0.2.40"), Worker: "a", Principal: "alice", Terminal: info.ID, RunGeneration: info.Generation})
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	readUntil(first, "READY")
	if e = first.WS.Write(ctx, websocket.MessageBinary, contract.Frame(contract.FrameInput, []byte("once\r"))); e != nil {
		t.Fatal(e)
	}
	got := readUntil(first, "MARK:once")
	if bytes.Count(got, []byte("MARK:once")) != 1 {
		t.Fatalf("duplicate input marker %q", got)
	}
	page, e := tty.ReadOutput(nil, 65536)
	if e != nil || !strings.Contains(string(page.Data), "MARK:once") {
		t.Fatal("missing retained PTY bytes")
	}
	proxy.Set(faultBlackhole)
	if e = proxy.Await(ctx, func(x faultObservation) bool { return x.DroppedToBackend+x.DroppedToClient > 0 }); e != nil {
		t.Fatal(e)
	}
	// A half-open TCP path carries no FIN. The control keepalive owns detection;
	// the independent terminal manager must still retain the exact run.
	seen(0, 33*time.Second)
	first.Close()
	if _, e = tty.Input(ctx, session.InputRequest{ClientRequestID: "fixture-offline-1", Text: "offline", Submit: true}); e != nil {
		t.Fatal(e)
	}
	proxy.Set(faultForward)
	seen(1, 15*time.Second)
	old, e := m.Get(info.ID)
	if e != nil || old != tty || old.Info().Generation != info.Generation {
		t.Fatal("original native PTY replaced")
	}
	second, e := d.Open(ctx, "source-session", DataSpec{SourceIP: netip.MustParseAddr("192.0.2.40"), Worker: "a", Principal: "alice", Terminal: info.ID, RunGeneration: info.Generation, Offset: page.End})
	if e != nil {
		t.Fatal(e)
	}
	defer second.Close()
	replay := readUntil(second, "MARK:offline")
	if bytes.Contains(replay, []byte("MARK:once")) || bytes.Count(replay, []byte("MARK:offline")) != 1 {
		t.Fatalf("wrong native replay %q", replay)
	}
}
