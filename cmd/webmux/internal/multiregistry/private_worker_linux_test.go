//go:build linux

package multiregistry

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
)

func TestPrivateWorkerExactRunUnixPeerAndCleanup(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("fixture must run without privileges")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	d, e := os.MkdirTemp("/tmp", "wm-u-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(d)
	uid, gid := uint32(os.Getuid()), uint32(os.Getgid())
	generation := strings.Repeat("a", 32)
	p := filepath.Join(d, strconv.FormatUint(uint64(uid), 10)+"-"+generation+".sock")
	listener, e := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	pins, e := workerPathPins(p, "fixture-user", uid, gid)
	if e != nil {
		t.Fatal(e)
	}
	m := session.NewManager(session.Options{DefaultCwd: t.TempDir(), PTYBackend: "inproc", MaxSessions: 1, ScrollbackBytes: 64 << 10})
	terminal, e := m.Create(session.CreateInput{Cmd: []string{"/bin/sh", "-c", "stty -echo; printf 'ready\\n'; while IFS= read -r x; do printf 'MARK:%s\\n' \"$x\"; done"}})
	if e != nil {
		t.Fatal(e)
	}
	info := terminal.Info()
	defer m.Close(info.ID)
	// The synthetic positive case uses the actual kernel UID of this unprivileged
	// test to check SO_PEERCRED. The production entry separately requires distinct
	// worker/gateway UIDs and a root-owned inherited pathname.
	svc, stop := context.WithCancel(ctx)
	defer stop()
	s := privateAttachServer(svc, uid, pins, m)
	done := make(chan error, 1)
	go func() { done <- s.Serve(listener) }()
	defer func() { _ = s.Close(); <-done }()
	tr := &http.Transport{DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, "unix", p)
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	query := url.Values{"uid": {strconv.FormatUint(uint64(uid), 10)}, "gid": {strconv.FormatUint(uint64(gid), 10)}, "name": {pins.name}, "worker": {generation}, "terminal": {info.ID}, "run": {info.Generation}, "offset": {"0"}}
	target := func(v url.Values) string { return "ws://" + privateWorkerHost + privateWorkerRoute + "?" + v.Encode() }
	denied := func(v url.Values) {
		t.Helper()
		ws, r, e := websocket.Dial(ctx, target(v), &websocket.DialOptions{HTTPClient: client})
		if ws != nil {
			_ = ws.CloseNow()
		}
		if e == nil || r == nil || r.StatusCode != 404 {
			t.Fatalf("bad exact-run boundary: response=%v err=%v", r, e)
		}
	}
	checkField := func(key, value string) {
		t.Helper()
		previous := query.Get(key)
		query.Set(key, value)
		denied(query)
		query.Set(key, previous)
	}
	checkField("worker", strings.Repeat("b", 32))
	checkField("terminal", "unknown")
	checkField("run", "unknown-run")
	checkField("offset", "garbage")
	checkField("offset", "18446744073709551615")
	checkField("gid", "1")
	checkField("name", "other-local")
	query.Add("offset", "0")
	denied(query)
	query.Set("offset", "0")
	ws, _, e := websocket.Dial(ctx, target(query), &websocket.DialOptions{HTTPClient: client})
	if e != nil {
		t.Fatal(e)
	}
	defer ws.CloseNow()
	if e = ws.Write(ctx, websocket.MessageBinary, contract.Frame(contract.FrameInput, []byte("exact\r"))); e != nil {
		t.Fatal(e)
	}
	var output []byte
	for !bytes.Contains(output, []byte("MARK:exact")) {
		_, f, e := ws.Read(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if len(f) > 1 && f[0] == contract.FrameOutput {
			output = append(output, f[1:]...)
		}
	}
	if bytes.Count(output, []byte("MARK:exact")) != 1 {
		t.Fatal("duplicate native input")
	}
	stop()
	read, finish := context.WithTimeout(ctx, time.Second)
	defer finish()
	for {
		_, _, e = ws.Read(read)
		if e != nil {
			if errors.Is(e, context.DeadlineExceeded) {
				t.Fatal("worker attachment survived service cancellation")
			}
			break
		}
	}
	if current, e := m.Get(info.ID); e != nil || current != terminal || current.Info().Generation != info.Generation {
		t.Fatal("service cancellation stopped/replaced original PTY")
	}
}

func TestPrivateWorkerRejectsTCPAndMismatchedPeer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m := session.NewManager(session.Options{DefaultCwd: t.TempDir(), PTYBackend: "inproc"})
	pins := workerPins{uid: 1234, gid: 1234, name: "fixture-user", generation: strings.Repeat("a", 32)}
	for _, network := range []string{"tcp", "unix"} {
		t.Run(network, func(t *testing.T) {
			d, e := os.MkdirTemp("/tmp", "wm-n-")
			if e != nil {
				t.Fatal(e)
			}
			defer os.RemoveAll(d)
			addr := "127.0.0.1:0"
			if network == "unix" {
				addr = filepath.Join(d, "peer.sock")
			}
			l, e := net.Listen(network, addr)
			if e != nil {
				t.Fatal(e)
			}
			defer l.Close()
			s := privateAttachServer(ctx, uint32(os.Getuid()+1), pins, m)
			done := make(chan error, 1)
			go func() { done <- s.Serve(l) }()
			defer func() { _ = s.Close(); <-done }()
			transport := &http.Transport{DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(c, network, l.Addr().String())
			}}
			defer transport.CloseIdleConnections()
			req, e := http.NewRequestWithContext(ctx, "GET", "http://"+privateWorkerHost+privateWorkerRoute+"?uid=1234&gid=1234&name=fixture-user&worker="+pins.generation+"&terminal=fixture&run=fixture&offset=0", nil)
			if e != nil {
				t.Fatal(e)
			}
			httpClient := http.Client{Transport: transport}
			r, e := httpClient.Do(req)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Body.Close()
			if r.StatusCode != 404 {
				t.Fatal(r.StatusCode)
			}
		})
	}
}
