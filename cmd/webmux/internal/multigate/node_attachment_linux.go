//go:build linux

package multigate

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/fleetlocal"
)

const (
	nodeAttachHost  = "webmux-node-worker.internal"
	nodeAttachRoute = "/__webmux/node-attach"
	nodeInputLimit  = 4097
	nodeAttachLimit = 16
	nodeAttachIO    = 5 * time.Second
)

type nodeTerminalWire interface {
	Read(context.Context) (websocket.MessageType, []byte, error)
	Write(context.Context, websocket.MessageType, []byte) error
	CloseNow() error
}

type resolveNodeTerminal func(context.Context, multiregistry.DataSpec) (*CheckedLocalTerminal, error)
type dialNodeTerminal func(context.Context, string, url.URL) (nodeTerminalWire, error)

// NewNodeAttachmentPreparer is private node assembly only. Pass the result to
// the authenticated outbound WorkerControl.RunData. This never launches a
// worker, accepts a browser request, or reuses a prior broker lookup.
func NewNodeAttachmentPreparer(lookup *NodeBrokerLookup, gatewayGID uint32) (multiregistry.PrepareData, error) {
	if lookup == nil || lookup.dir != fleetlocal.OrdinaryDir ||
		gatewayGID == 0 || gatewayGID == ^uint32(0) || os.Getuid() == 0 ||
		os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() ||
		uint32(os.Getegid()) != gatewayGID || !protectedNodeWorkers() ||
		fleetlocal.CheckDirectory(gatewayGID) != nil {
		return nil, multiregistry.ErrInvalid
	}
	return prepareNodeAttachment(lookup.ResolveAttached, privateNodeDial(gatewayGID)), nil
}

func protectedNodeWorkers() bool {
	for p := fleetlocal.WorkerDir; ; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
			return false
		}
		owner, ok := st.Sys().(*syscall.Stat_t)
		if !ok || owner.Uid != 0 {
			return false
		}
		if p == "/" {
			return true
		}
	}
}

func privateNodeDial(gid uint32) dialNodeTerminal {
	return func(ctx context.Context, path string, u url.URL) (nodeTerminalWire, error) {
		// The fixed node-only path comes from the fresh broker-checked UID and
		// worker generation. The peer credentials come from the kernel, not HTTP.
		if !protectedNodeWorkers() || fleetlocal.CheckDirectory(gid) != nil ||
			fleetlocal.CheckSocketPath(path, gid) != nil {
			return nil, multiregistry.ErrAttachment
		}
		tr := &http.Transport{
			Proxy: nil,
			DialContext: func(c context.Context, network, address string) (net.Conn, error) {
				if network != "tcp" || address != nodeAttachHost+":80" {
					return nil, multiregistry.ErrAttachment
				}
				return unixDial(c, path, 0)
			},
			DisableKeepAlives:      true,
			DisableCompression:     true,
			ResponseHeaderTimeout:  nodeAttachIO,
			MaxResponseHeaderBytes: 8 << 10,
		}
		defer tr.CloseIdleConnections()
		client := &http.Client{
			Transport:     tr,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		ws, response, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
			HTTPClient:      client,
			CompressionMode: websocket.CompressionDisabled,
		})
		if err != nil {
			if response != nil && response.Body != nil {
				_ = response.Body.Close()
			}
			return nil, multiregistry.ErrAttachment
		}
		ws.SetReadLimit(multiregistry.TerminalOutputFrameLimit)
		return ws, nil
	}
}

func pairedNodeTarget(local *CheckedLocalTerminal, spec multiregistry.DataSpec) (string, url.URL, error) {
	want := multiregistry.TerminalBinding{Worker: spec.Worker, Principal: spec.Principal, Terminal: spec.Terminal, RunGeneration: spec.RunGeneration}
	if local == nil || local.binding != want || local.lifetime == nil || local.lifetime.Err() != nil ||
		local.owner.UID == 0 || local.owner.GID == 0 || !validUser(local.owner.Name) ||
		!validGeneration(local.workerGeneration) {
		return "", url.URL{}, multiregistry.ErrAttachment
	}
	uid := strconv.FormatUint(uint64(local.owner.UID), 10)
	if filepath.Base(local.socket) != uid+"-"+local.workerGeneration+".sock" {
		return "", url.URL{}, multiregistry.ErrAttachment
	}
	path, err := fleetlocal.PairPath(local.socket, local.owner.UID)
	if err != nil {
		return "", url.URL{}, multiregistry.ErrAttachment
	}
	params := url.Values{
		"uid": {uid}, "gid": {strconv.FormatUint(uint64(local.owner.GID), 10)}, "name": {local.owner.Name},
		"worker": {local.workerGeneration}, "terminal": {want.Terminal}, "run": {want.RunGeneration},
		"offset": {strconv.FormatUint(spec.Offset, 10)},
	}
	q := params.Encode()
	if len(q) > 1024 {
		return "", url.URL{}, multiregistry.ErrAttachment
	}
	return path, url.URL{Scheme: "ws", Host: nodeAttachHost, Path: nodeAttachRoute, RawQuery: q}, nil
}

func prepareNodeAttachment(resolve resolveNodeTerminal, dial dialNodeTerminal) multiregistry.PrepareData {
	active := make(chan struct{}, nodeAttachLimit)
	return func(ctx context.Context, spec multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
		if spec.Operation != "" || resolve == nil || dial == nil || ctx.Err() != nil || !multiregistry.ValidSourceIP(spec.SourceIP) {
			return nil, multiregistry.ErrAttachment
		}
		select {
		case active <- struct{}{}:
		default:
			return nil, multiregistry.ErrBusy
		}
		adopted := false
		defer func() {
			if !adopted {
				<-active
			}
		}()
		deadline, stopHandshake := context.WithTimeout(ctx, nodeAttachIO)
		defer stopHandshake()
		local, err := resolve(deadline, spec)
		if err != nil || deadline.Err() != nil {
			return nil, multiregistry.ErrAttachment
		}
		path, target, err := pairedNodeTarget(local, spec)
		if err != nil {
			return nil, err
		}
		life, cancel := context.WithCancel(ctx)
		stopGrant := context.AfterFunc(local.lifetime, cancel)
		handshake, cancelDial := context.WithCancel(deadline)
		stopDial := context.AfterFunc(life, cancelDial)
		socket, err := dial(handshake, path, target)
		dialDone := handshake.Err()
		stopDial()
		cancelDial()
		if err != nil || socket == nil || dialDone != nil || life.Err() != nil || local.lifetime.Err() != nil {
			// No untrusted error, address or query strings cross the attach boundary.
			stopGrant()
			cancel()
			if socket != nil {
				_ = socket.CloseNow()
			}
			return nil, multiregistry.ErrAttachment
		}
		var once sync.Once
		finish := func() {
			once.Do(func() {
				stopGrant()
				cancel()
				_ = socket.CloseNow()
				<-active
			})
		}
		adopted = true
		// WorkerControl may fail before it invokes the prepared callback.
		stopOnCancel := context.AfterFunc(life, finish)
		var executed atomic.Bool
		return func(serveCtx context.Context, upstream *websocket.Conn) error {
			if !executed.CompareAndSwap(false, true) {
				return multiregistry.ErrAttachment
			}
			defer func() { stopOnCancel(); finish() }()
			if upstream == nil || life.Err() != nil || serveCtx.Err() != nil {
				return multiregistry.ErrAttachment
			}
			stopServe := context.AfterFunc(serveCtx, cancel)
			defer stopServe()
			upstream.SetReadLimit(nodeInputLimit)
			return relayNodeTerminal(life, upstream, socket, spec.RunGeneration, spec.Offset, nodeAttachIO)
		}, nil
	}
}

func relayNodeTerminal(ctx context.Context, upstream, worker nodeTerminalWire, run string, offset uint64, sendBudget time.Duration) error {
	ioctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 2)
	var pumps sync.WaitGroup
	pumps.Go(func() { done <- pumpNodeInput(ioctx, upstream, worker, sendBudget) })
	pumps.Go(func() { done <- pumpNodeOutput(ioctx, worker, upstream, run, offset, sendBudget) })
	result := <-done
	cancel()
	_ = upstream.CloseNow()
	_ = worker.CloseNow()
	pumps.Wait() // Join teardown separately; preserve the first error.
	return result
}

func nodeFrameSend(ctx context.Context, to nodeTerminalWire, p []byte, budget time.Duration) error {
	if budget <= 0 {
		return multiregistry.ErrInvalid
	}
	writing, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	return to.Write(writing, websocket.MessageBinary, p)
}

func nodeInputFrame(p []byte) ([]byte, error) {
	if len(p) < 2 || len(p) > nodeInputLimit {
		return nil, multiregistry.ErrInvalid
	}
	switch p[0] {
	case contract.FrameInput:
		return p, nil
	case contract.FrameResize:
		var size contract.TerminalResize
		if json.Unmarshal(p[1:], &size) != nil || size.Cols == 0 || size.Rows == 0 ||
			size.Cols > contract.MaxTerminalDimension || size.Rows > contract.MaxTerminalDimension {
			return nil, multiregistry.ErrInvalid
		}
		b, err := json.Marshal(size)
		if err != nil {
			return nil, err
		}
		return contract.Frame(contract.FrameResize, b), nil
	default:
		return nil, multiregistry.ErrInvalid
	}
}

func pumpNodeInput(ctx context.Context, from, to nodeTerminalWire, budget time.Duration) error {
	for {
		kind, data, err := from.Read(ctx)
		if err != nil {
			return err
		}
		if kind != websocket.MessageBinary {
			return multiregistry.ErrInvalid
		}
		data, err = nodeInputFrame(data)
		if err != nil {
			return err
		}
		if err = nodeFrameSend(ctx, to, data, budget); err != nil {
			return err
		}
	}
}

type nodeReplayEnvelope struct {
	run             string
	offset          uint64
	position        *contract.StreamPosition
	snapshot        bool
	appendRemaining uint64
}

func (e *nodeReplayEnvelope) validate(p []byte) error {
	if len(p) == 0 || len(p) > multiregistry.TerminalOutputFrameLimit {
		return multiregistry.ErrInvalid
	}
	switch p[0] {
	case contract.FramePosition:
		var position contract.StreamPosition
		if len(p) > 1024 || e.position != nil || json.Unmarshal(p[1:], &position) != nil ||
			position.Generation != e.run || position.Start > position.End ||
			(position.Mode != "append" && position.Mode != "reset") ||
			(position.Mode == "append" && position.Start != e.offset) ||
			(position.Mode == "reset" && position.Truncated && position.Start != position.End) {
			return multiregistry.ErrAttachment
		}
		e.position = &position
		e.snapshot = position.Mode == "reset"
		if position.Mode == "append" {
			e.appendRemaining = position.End - position.Start
		}
	case contract.FrameSnapshot:
		if !e.snapshot || e.position == nil ||
			(!e.position.Truncated && uint64(len(p)-1) != e.position.End-e.position.Start) {
			return multiregistry.ErrAttachment
		}
		e.snapshot = false
	case contract.FrameOutput:
		if e.position == nil || e.snapshot || len(p) < 2 {
			return multiregistry.ErrAttachment
		}
		if e.appendRemaining != 0 {
			n := uint64(len(p) - 1)
			if n > e.appendRemaining {
				return multiregistry.ErrAttachment
			}
			e.appendRemaining -= n
		}
	case contract.FrameControl, contract.FrameState, contract.FrameExit:
		if !json.Valid(p[1:]) || (p[0] != contract.FrameControl && (e.position == nil || e.snapshot || e.appendRemaining != 0)) {
			return multiregistry.ErrInvalid
		}
	default:
		return multiregistry.ErrInvalid
	}
	return nil
}

func pumpNodeOutput(ctx context.Context, from, to nodeTerminalWire, run string, offset uint64, budget time.Duration) error {
	// No queue or byte-stream proxy. One bounded native message is passed to
	// the authenticated coordinator at a time, with a hard write deadline.
	envelope := nodeReplayEnvelope{run: run, offset: offset}
	for {
		kind, data, err := from.Read(ctx)
		if err != nil {
			return err
		}
		if kind != websocket.MessageBinary {
			return multiregistry.ErrInvalid
		}
		if err = envelope.validate(data); err != nil {
			return err
		}
		if err = nodeFrameSend(ctx, to, data, budget); err != nil {
			return err
		}
		if data[0] == contract.FrameExit {
			return nil
		}
	}
}
