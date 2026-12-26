//go:build linux

package multiregistry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
)

func TestNativeTerminalSurvivesCoordinatorStateRestart(t *testing.T) {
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
	var active atomic.Value
	active.Store(routes)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { active.Load().(*http.ServeMux).ServeHTTP(w, r) }))
	t.Cleanup(server.Close)
	proxy := newLocalFaultProxy(t, netip.MustParseAddrPort(server.Listener.Addr().String()))
	client := server.Client()
	URL := "wss://" + proxy.Addr() + prefix
	w := WorkerControl{URL: URL + "/control", ID: "a", Credential: secret}
	m := session.NewManager(session.Options{DefaultCwd: t.TempDir(), ScrollbackBytes: 64 << 10, PTYBackend: "inproc", MaxSessions: 1})
	tty, e := m.Create(session.CreateInput{Cmd: []string{"/bin/sh", "-c", "stty -echo; printf 'READY\n'; while IFS= read -r l; do if [ \"$l\" = burst ]; then dd if=/dev/zero bs=65536 count=256 2>/dev/null; fi; printf 'MARK:%s\n' \"$l\"; done"}})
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
	proxy.Set(faultReject)
	seen(0, 7*time.Second)
	first.Close()
	if _, e = tty.Input(ctx, session.InputRequest{ClientRequestID: "fixture-offline-1", Text: "offline", Submit: true}); e != nil {
		t.Fatal(e)
	}
	next, e := NewEndpoint([]Enrollment{{Worker: Worker{ID: "a", Label: "native A"}, ControlDigest: digest}})
	if e != nil {
		t.Fatal(e)
	}
	newData, e := NewDataEndpoint(next)
	if e != nil {
		t.Fatal(e)
	}
	newRoutes := http.NewServeMux()
	newRoutes.Handle(prefix+"/control", next)
	newRoutes.Handle(prefix+"/data", newData)
	active.Store(newRoutes)
	c, d = next, newData
	startRecovery := time.Now()
	proxy.Set(faultForward)
	seen(1, 12*time.Second)
	registeredAfter := time.Since(startRecovery)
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
	t.Logf("recovery: control registered after %v; retained native cursor replay after %v", registeredAfter, time.Since(startRecovery))
	if bytes.Contains(replay, []byte("MARK:once")) || bytes.Count(replay, []byte("MARK:offline")) != 1 {
		t.Fatalf("wrong native replay %q", replay)
	}
	last := second
	previous := "MARK:offline"
	for i := 0; i < 4; i++ {
		page, e = tty.ReadOutput(nil, 65536)
		if e != nil {
			t.Fatal(e)
		}
		proxy.Set(faultReject)
		seen(0, 7*time.Second)
		last.Close()
		marker := fmt.Sprintf("flap-%d", i)
		if _, e = tty.Input(ctx, session.InputRequest{ClientRequestID: marker, Text: marker, Submit: true}); e != nil {
			t.Fatal(e)
		}
		cycleStart := time.Now()
		proxy.Set(faultForward)
		seen(1, 8*time.Second)
		last, e = d.Open(ctx, "source-session", DataSpec{SourceIP: netip.MustParseAddr("192.0.2.40"), Worker: "a", Principal: "alice", Terminal: info.ID, RunGeneration: info.Generation, Offset: page.End})
		if e != nil {
			t.Fatal(e)
		}
		defer last.Close()
		replayed := readUntil(last, "MARK:"+marker)
		if bytes.Contains(replayed, []byte(previous)) || bytes.Count(replayed, []byte("MARK:"+marker)) != 1 {
			t.Fatalf("cycle %d wrong replay %q", i, replayed)
		}
		if existing, e := m.Get(info.ID); e != nil || existing != tty {
			t.Fatal("flap replaced the native terminal")
		}
		t.Logf("observed flap %d recovered native output in %v", i+1, time.Since(cycleStart))
		previous = "MARK:" + marker
	}

	page, e = tty.ReadOutput(nil, 65536)
	if e != nil {
		t.Fatal(e)
	}
	// A downstream/WebSocket reader remains connected but consumes no more frames.
	// The production output deadline must release the subscription, not the PTY.
	startSlow := time.Now()
	if _, e = tty.Input(ctx, session.InputRequest{ClientRequestID: "slow-burst", Text: "burst", Submit: true}); e != nil {
		t.Fatal(e)
	}
	testClock := time.NewTicker(20 * time.Millisecond)
	defer testClock.Stop()
	deadline := time.NewTimer(16 * time.Second)
	defer deadline.Stop()
	for {
		resume.mu.Lock()
		detached := resume.active == nil
		resume.mu.Unlock()
		tail, err := tty.ReadOutput(nil, 65536)
		if detached && err == nil && bytes.Contains(tail.Data, []byte("MARK:burst")) {
			break
		}
		select {
		case <-testClock.C:
		case <-deadline.C:
			t.Fatal("slow reader did not detach or native PTY stopped processing")
		}
	}
	if live, e := m.Get(info.ID); e != nil || live != tty {
		t.Fatal("slow reader stopped native terminal")
	}
	t.Logf("slow reader released and native burst completed after %v", time.Since(startSlow))
	last.Close()
	newReader, e := d.Open(ctx, "source-session", DataSpec{SourceIP: netip.MustParseAddr("192.0.2.40"), Worker: "a", Principal: "alice", Terminal: info.ID, RunGeneration: info.Generation, Offset: page.End})
	if e != nil {
		t.Fatal(e)
	}
	defer newReader.Close()
	readCtx, cancelRead := context.WithTimeout(ctx, 5*time.Second)
	defer cancelRead()
	for {
		_, frame, err := newReader.WS.Read(readCtx)
		if err != nil {
			t.Fatal(err)
		}
		if len(frame) < 2 || frame[0] != contract.FramePosition {
			continue
		}
		var status contract.StreamPosition
		if json.Unmarshal(frame[1:], &status) != nil || status.Mode != "reset" || !status.Truncated || status.Generation != info.Generation || status.Start <= page.End {
			t.Fatalf("expired cursor falsely advertised as continuous: %+v", status)
		}
		break
	}
	if _, e = tty.Input(ctx, session.InputRequest{ClientRequestID: "after-overflow", Text: "after-gap", Submit: true}); e != nil {
		t.Fatal(e)
	}
	readUntil(newReader, "MARK:after-gap")

}
