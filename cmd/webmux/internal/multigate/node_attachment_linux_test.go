//go:build linux

package multigate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/fleetlocal"
)

type fakeNodeWire struct {
	read   func(context.Context) (websocket.MessageType, []byte, error)
	write  func(context.Context, websocket.MessageType, []byte) error
	closed chan struct{}
	once   sync.Once
}

func (f *fakeNodeWire) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	if f.read != nil {
		return f.read(ctx)
	}
	<-ctx.Done()
	return 0, nil, ctx.Err()
}

func (f *fakeNodeWire) Write(ctx context.Context, kind websocket.MessageType, p []byte) error {
	if f.write != nil {
		return f.write(ctx, kind, p)
	}
	return nil
}

func (f *fakeNodeWire) CloseNow() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func TestPrepareNodeAttachmentResolvesFreshAndDetachesWithoutCallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	life, revoke := context.WithCancel(ctx)
	defer revoke()
	gen := strings.Repeat("a", 32)
	spec := multiregistry.DataSpec{
		Worker: "node-test", Principal: "opaque-owner", Terminal: "tty-a",
		RunGeneration: "run-a", Offset: 19, SourceIP: netip.MustParseAddr("2001:db8::31"),
	}
	ordinary := fleetlocal.OrdinaryDir + "/11001-" + gen + ".sock"
	dials, resolutions := 0, 0
	var handles []*fakeNodeWire
	lookup := func(_ context.Context, got multiregistry.DataSpec) (*CheckedLocalTerminal, error) {
		resolutions++
		if got.SourceIP != spec.SourceIP {
			t.Fatal("signed source was overwritten before broker lookup")
		}
		return &CheckedLocalTerminal{owner: User{11001, 21001, "name@example.test"},
			socket: ordinary, workerGeneration: gen, lifetime: life,
			binding: multiregistry.TerminalBinding{Worker: spec.Worker, Principal: spec.Principal,
				Terminal: spec.Terminal, RunGeneration: spec.RunGeneration}}, nil
	}
	dial := func(_ context.Context, path string, u url.URL) (nodeTerminalWire, error) {
		dials++
		q := u.Query()
		if path != fleetlocal.WorkerDir+"/11001-"+gen+".sock" ||
			u.Scheme != "ws" || u.Host != nodeAttachHost || u.Path != nodeAttachRoute ||
			len(q) != 7 || q.Get("uid") != "11001" || q.Get("gid") != "21001" ||
			q.Get("name") != "name@example.test" || q.Get("worker") != gen ||
			q.Get("terminal") != "tty-a" || q.Get("run") != "run-a" || q.Get("offset") != "19" ||
			strings.Contains(u.RawQuery, "db8") || strings.Contains(u.RawQuery, "opaque") {
			t.Fatal("private dial did not preserve exact local pins")
		}
		f := &fakeNodeWire{closed: make(chan struct{})}
		handles = append(handles, f)
		return f, nil
	}
	prepare := prepareNodeAttachment(lookup, dial)
	for range 2 {
		serve, err := prepare(ctx, spec)
		if err != nil || serve == nil {
			t.Fatal("attach was not prepared", err)
		}
	}
	bad := spec
	bad.RunGeneration = "replacement-run"
	if _, err := prepare(ctx, bad); !errors.Is(err, multiregistry.ErrAttachment) {
		t.Fatal("replacement run not denied", err)
	}
	bad = spec
	bad.SourceIP = netip.Addr{}
	if _, err := prepare(ctx, bad); !errors.Is(err, multiregistry.ErrAttachment) {
		t.Fatal("missing attested source not denied", err)
	}
	if resolutions != 3 || dials != 2 {
		t.Fatalf("wrong fresh lookup/dial counts %d/%d", resolutions, dials)
	}
	revoke()
	for _, f := range handles {
		select {
		case <-f.closed:
		case <-time.After(time.Second):
			t.Fatal("abandoned prepare did not close on revocation")
		}
	}
	if _, err := prepare(ctx, spec); !errors.Is(err, multiregistry.ErrAttachment) || dials != 2 {
		t.Fatal("revoked terminal dial was reopened", err)
	}
}

func nodePositionTestFrame(t *testing.T, run, mode string, start, end uint64) []byte {
	t.Helper()
	payload, err := json.Marshal(contract.StreamPosition{Generation: run, Mode: mode, Start: start, End: end})
	if err != nil {
		t.Fatal(err)
	}
	return contract.Frame(contract.FramePosition, payload)
}

func TestNodeReplayPreservesMaximumSnapshotAndCursorBeforeLiveOutput(t *testing.T) {
	position := nodePositionTestFrame(t, "run-a", "reset", 5, 5+(2<<20))
	snapshot := make([]byte, multiregistry.TerminalOutputFrameLimit)
	snapshot[0] = contract.FrameSnapshot
	copy(snapshot[1:], []byte("first bytes"))
	copy(snapshot[len(snapshot)-10:], []byte("last bytes"))
	frames := [][]byte{position, snapshot, contract.Frame(contract.FrameState, []byte("{}")),
		contract.Frame(contract.FrameOutput, []byte("live")), contract.Frame(contract.FrameExit, []byte("{\"exitCode\":0}"))}
	i, sent := 0, 0
	from := &fakeNodeWire{closed: make(chan struct{}), read: func(ctx context.Context) (websocket.MessageType, []byte, error) {
		if i == len(frames) {
			return 0, nil, errors.New("unexpected additional read")
		}
		f := frames[i]
		i++
		return websocket.MessageBinary, f, nil
	}}
	to := &fakeNodeWire{closed: make(chan struct{}), write: func(_ context.Context, typ websocket.MessageType, p []byte) error {
		if typ != websocket.MessageBinary || !bytes.Equal(p, frames[sent]) {
			t.Fatal("binary replay was split or changed")
		}
		sent++
		return nil
	}}
	if err := pumpNodeOutput(context.Background(), from, to, "run-a", 0, time.Second); err != nil || sent != len(frames) {
		t.Fatal("maximum replay did not complete", sent, err)
	}
}

func TestNodeTerminalEnvelopeDeniesNonNativeOrInconsistentFrames(t *testing.T) {
	p := &nodeReplayEnvelope{run: "run-a", offset: 17}
	if p.validate(make([]byte, multiregistry.TerminalOutputFrameLimit+1)) == nil ||
		p.validate(nodePositionTestFrame(t, "replacement", "append", 17, 20)) == nil ||
		p.validate(nodePositionTestFrame(t, "run-a", "append", 16, 20)) == nil {
		t.Fatal("oversized output, stale run, or changed cursor was accepted")
	}
	if err := p.validate(nodePositionTestFrame(t, "run-a", "reset", 10, 13)); err != nil {
		t.Fatal(err)
	}
	if p.validate(contract.Frame(contract.FrameOutput, []byte("early"))) == nil ||
		p.validate(contract.Frame(contract.FrameSnapshot, []byte("xy"))) == nil {
		t.Fatal("live bytes or wrong snapshot length accepted before replay completion")
	}
	if _, err := nodeInputFrame(make([]byte, nodeInputLimit+1)); err == nil {
		t.Fatal("oversized client input")
	}
	for _, frame := range [][]byte{
		{contract.FrameSubmit, 'x'}, {contract.FrameReplay, 'x'},
		contract.Frame(contract.FrameResize, []byte("{\"cols\":1001,\"rows\":24}")),
	} {
		if _, err := nodeInputFrame(frame); err == nil {
			t.Fatal("non-terminal operation got into private pipe")
		}
	}
}

func TestNodeRelaySlowReaderAndCancellationCloseBothPeers(t *testing.T) {
	for _, cancelExplicit := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		up := &fakeNodeWire{closed: make(chan struct{})}
		local := &fakeNodeWire{closed: make(chan struct{})}
		started := make(chan struct{})
		readOnce := false
		up.read = func(ctx context.Context) (websocket.MessageType, []byte, error) {
			if !readOnce {
				readOnce = true
				return websocket.MessageBinary, contract.Frame(contract.FrameInput, []byte("a")), nil
			}
			<-ctx.Done()
			return 0, nil, ctx.Err()
		}
		local.write = func(ctx context.Context, _ websocket.MessageType, _ []byte) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		done := make(chan error, 1)
		go func() { done <- relayNodeTerminal(ctx, up, local, "run", 0, 50*time.Millisecond) }()
		select {
		case <-started:
		case <-time.After(time.Second):
			cancel()
			t.Fatal("relay never reached blocked writer")
		}
		if cancelExplicit {
			cancel()
		}
		select {
		case err := <-done:
			if err == nil || (!cancelExplicit && !errors.Is(err, context.DeadlineExceeded)) {
				t.Fatal("blocked relay did not time out", err)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatal("blocked relay survived terminal context")
		}
		cancel()
		for _, f := range []*fakeNodeWire{up, local} {
			select {
			case <-f.closed:
			default:
				t.Fatal("one peer was left open")
			}
		}
	}
}

func TestNodeRelayReturnsFirstErrorAndJoinsBothDirections(t *testing.T) {
	for _, name := range []string{"input", "output"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			first := errors.New("synthetic first relay failure")
			started := make(chan struct{})
			retired := make(chan struct{})
			a := &fakeNodeWire{closed: make(chan struct{})}
			b := &fakeNodeWire{closed: make(chan struct{})}
			a.read = func(ctx context.Context) (websocket.MessageType, []byte, error) {
				select {
				case <-started:
					return 0, nil, first
				case <-ctx.Done():
					return 0, nil, ctx.Err()
				}
			}
			b.read = func(ctx context.Context) (websocket.MessageType, []byte, error) {
				close(started)
				<-ctx.Done()
				close(retired)
				return 0, nil, ctx.Err()
			}
			if name == "output" {
				a, b = b, a
			}
			result := make(chan error, 1)
			go func() { result <- relayNodeTerminal(ctx, a, b, "run", 0, 50*time.Millisecond) }()
			select {
			case err := <-result:
				if !errors.Is(err, first) {
					t.Fatal("teardown changed the first relay error", err)
				}
			case <-ctx.Done():
				t.Fatal("relay did not join")
			}
			for _, stopped := range []<-chan struct{}{retired, a.closed, b.closed} {
				select {
				case <-stopped:
				default:
					t.Fatal("relay returned without retiring both peers and its second pump")
				}
			}
		})
	}
}
