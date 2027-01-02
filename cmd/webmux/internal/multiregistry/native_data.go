package multiregistry

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	nativewire "github.com/rainchan/webmux/internal/wire"
)

// NativeLookup must return the existing registered terminal binding and its
// node-local authorizer. Binding lookup must never create a new worker or PTY.
type NativeLookup func(DataSpec) (*NativeTerminalResume, ResolveOwner, error)

func PrepareNativeData(lookup NativeLookup) PrepareData {
	return func(ctx context.Context, s DataSpec) (func(context.Context, *websocket.Conn) error, error) {
		if s.Operation != "" || lookup == nil {
			return nil, ErrAttachment
		}
		r, authorize, err := lookup(s)
		if err != nil || r == nil || authorize == nil {
			return nil, ErrAttachment
		}
		b := TerminalBinding{Worker: s.Worker, Principal: s.Principal, Terminal: s.Terminal, RunGeneration: s.RunGeneration}
		a, err := r.Attach(ctx, b, s.Offset, authorize)
		if err != nil {
			return nil, ErrAttachment
		}
		return func(ctx context.Context, ws *websocket.Conn) error {
			defer a.Close()
			return nativeData(ctx, ws, a)
		}, nil
	}
}

func nativeData(ctx context.Context, ws *websocket.Conn, a *NativeSubscription) error {
	alive, cancel := context.WithCancel(ctx)
	defer cancel()
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		for {
			kind, p, err := ws.Read(alive)
			if err != nil {
				return
			}
			if kind != websocket.MessageBinary || len(p) < 2 || len(p) > 4097 {
				continue
			}
			select {
			case <-a.Done():
				return
			default:
			}
			switch p[0] {
			case contract.FrameInput:
				var id [16]byte
				if _, e := rand.Read(id[:]); e != nil {
					return
				}
				a.terminal.Claim(a.sub)
				if _, e := a.terminal.Input(alive, session.InputRequest{ClientRequestID: base64.RawURLEncoding.EncodeToString(id[:]),
					Label: "cluster", Keys: [][]byte{p[1:]}}); e != nil {
					return
				}
			case contract.FrameResize:
				var size contract.TerminalResize
				if json.Unmarshal(p[1:], &size) == nil {
					_ = a.terminal.ResizeFrom(a.sub, size.Cols, size.Rows)
				}
			}
		}
	}()
	defer func() { cancel(); _ = ws.CloseNow(); <-readerDone }()
	for {
		select {
		case <-alive.Done():
			return alive.Err()
		case <-a.Done():
			return ErrAttachment
		case <-a.Slow():
			return ErrBusy
		case msg, ok := <-a.Output():
			if !ok {
				return nil
			}
			frame, err := nativeFrame(msg)
			if err == nil && len(frame) > 0 {
				limit, stop := context.WithTimeout(alive, ioLimit)
				err = ws.Write(limit, websocket.MessageBinary, frame)
				stop()
			}
			a.Release(msg)
			if err != nil {
				return err
			}
		}
	}
}

func nativeFrame(m session.Message) ([]byte, error) {
	switch {
	case m.Frame != nil:
		return m.Frame, nil
	case m.Position != nil:
		b, e := json.Marshal(nativewire.StreamPosition(*m.Position))
		if e != nil {
			return nil, e
		}
		return contract.Frame(contract.FramePosition, b), nil
	case m.Exit != nil:
		b, e := json.Marshal(contract.ExitFrame{ExitCode: *m.Exit})
		if e != nil {
			return nil, e
		}
		return contract.Frame(contract.FrameExit, b), nil
	default:
		return nil, nil
	}
}
