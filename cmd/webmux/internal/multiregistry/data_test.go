package multiregistry

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func dataCred(ch byte) (string, [32]byte) {
	b := []byte(strings.Repeat(string(ch), 32))
	return base64.RawURLEncoding.EncodeToString(b), sha256.Sum256(b)
}

func TestRealDataAttachAcrossTwoWSSNodes(t *testing.T) {
	ca, da := dataCred('A')
	cb, db := dataCred('B')
	control, e := NewEndpoint([]Enrollment{{Worker: Worker{ID: "a", Label: "Node A"}, ControlDigest: da}, {Worker: Worker{ID: "b", Label: "Node B"}, ControlDigest: db}})
	if e != nil {
		t.Fatal(e)
	}
	data, e := NewDataEndpoint(control)
	if e != nil {
		t.Fatal(e)
	}
	router := http.NewServeMux()
	router.Handle("/control", control)
	router.Handle("/data", data)
	ts := httptest.NewTLSServer(router)
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	u := "wss" + strings.TrimPrefix(ts.URL, "https")
	client := ts.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	var mu sync.Mutex
	inputs := 0
	prepare := func(worker, owner string) PrepareData {
		return func(_ context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
			if s.Worker != worker || s.Principal != owner || s.Terminal != "same-pty" || s.RunGeneration != "same-run" {
				return nil, ErrAttachment
			}
			return func(ctx context.Context, w *websocket.Conn) error {
				if e := w.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf("%s same-pty offset %d", worker, s.Offset))); e != nil {
					return e
				}
				for {
					kind, b, e := w.Read(ctx)
					if e != nil {
						return e
					}
					mu.Lock()
					inputs += len(b)
					mu.Unlock()
					if e = w.Write(ctx, kind, b); e != nil {
						return e
					}
				}
			}, nil
		}
	}
	makeWorker := func(id, secret, owner string) (context.CancelFunc, <-chan error) {
		w := WorkerControl{URL: u + "/control", ID: id, Credential: secret}
		cx, stop := context.WithCancel(ctx)
		ch := make(chan error, 1)
		go func() { ch <- w.runData(cx, client, u+"/data", prepare(id, owner)) }()
		return stop, ch
	}
	wait := func(n int) {
		t.Helper()
		x, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		for len(control.LiveWorkers()) != n {
			select {
			case <-control.Changes():
			case <-x.Done():
				t.Fatalf("workers not ready: %d", len(control.LiveWorkers()))
			}
		}
	}
	stopA, endA := makeWorker("a", ca, "alice")
	defer stopA()
	stopB, endB := makeWorker("b", cb, "bob")
	defer func() { stopB(); <-endB }()
	wait(2)
	open, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	spec := DataSpec{SourceIP: netip.MustParseAddr("192.0.2.40"), Worker: "a", Principal: "alice", Terminal: "same-pty", RunGeneration: "same-run", Offset: 7}
	attached, e := data.Open(open, "session-a", spec)
	if e != nil {
		t.Fatal(e)
	}
	defer attached.Close()
	kind, b, e := attached.WS.Read(open)
	if e != nil || kind != websocket.MessageText || string(b) != "a same-pty offset 7" {
		t.Fatalf("unexpected WSS data: %q %v", b, e)
	}
	if e = attached.WS.Write(open, websocket.MessageBinary, []byte("I")); e != nil {
		t.Fatal(e)
	}
	kind, b, e = attached.WS.Read(open)
	if e != nil || kind != websocket.MessageBinary || string(b) != "I" {
		t.Fatal("test byte was not delivered")
	}
	bad := spec
	bad.Worker = "b"
	if other, e := data.Open(open, "session-a", bad); e != ErrAttachment {
		if other != nil {
			other.Close()
		}
		t.Fatalf("other node allowed: %v", e)
	}
	attached.Close()
	stopA()
	<-endA
	wait(1)
	stopAgain, endAgain := makeWorker("a", ca, "alice")
	defer func() { stopAgain(); <-endAgain }()
	wait(2)
	spec.Offset = 8
	resumed, e := data.Open(open, "session-a", spec)
	if e != nil {
		t.Fatal(e)
	}
	defer resumed.Close()
	_, b, e = resumed.WS.Read(open)
	if e != nil || string(b) != "a same-pty offset 8" {
		t.Fatalf("reattach output %q %v", b, e)
	}
	mu.Lock()
	got := inputs
	mu.Unlock()
	if got != 1 {
		t.Fatalf("input delivered %d times", got)
	}
}
