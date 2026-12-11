//go:build linux || darwin

package session

import (
	"bufio"
	"context"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
)

type outputChunk struct {
	offset uint64
	data   []byte
}

type snapshotResult struct {
	data  []byte
	start uint64
	end   uint64
	ok    bool
	err   error
}

type ptydBackend struct {
	socketPath string
	pidPath    string
	ptydPID    int
	childPID   int

	mu              sync.Mutex
	conn            net.Conn
	writeMu         sync.Mutex
	lastOffset      uint64
	streaming       bool
	detached        bool
	exited          bool
	exitCode        int
	closed          bool
	nextSeq         uint32
	snapshotWaiters map[uint32]chan snapshotResult
	inputWaiters    map[uint32]chan ptyproto.InputAck
	submitWaiters   map[uint32]chan ptyproto.SubmitResp
	onRingJump      func(start, end uint64)
	onSubmit        func(ptycore.SubmissionStatus)

	stopCtx    context.Context
	stopCancel context.CancelFunc

	chunkCh   chan outputChunk
	exitCh    chan struct{}
	detachCh  chan struct{}
	ackCh     chan struct{}
	doneCh    chan struct{}
	chunkOnce sync.Once
	exitOnce  sync.Once
	detachSig sync.Once
	ackSig    sync.Once
	stopping  atomic.Bool
}

func (b *ptydBackend) closeChunks() {
	b.chunkOnce.Do(func() { close(b.chunkCh) })
}

func newPTYDBackend(socketPath, pidPath string, conn net.Conn, w ptyproto.WelcomeResp) *ptydBackend {
	stopCtx, stopCancel := context.WithCancel(context.Background())
	return &ptydBackend{
		socketPath:      socketPath,
		pidPath:         pidPath,
		ptydPID:         w.PtydPID,
		childPID:        w.ChildPID,
		conn:            conn,
		lastOffset:      w.RingEnd,
		snapshotWaiters: make(map[uint32]chan snapshotResult),
		inputWaiters:    make(map[uint32]chan ptyproto.InputAck),
		submitWaiters:   make(map[uint32]chan ptyproto.SubmitResp),
		stopCtx:         stopCtx,
		stopCancel:      stopCancel,
		chunkCh:         make(chan outputChunk, 256),
		exitCh:          make(chan struct{}),
		detachCh:        make(chan struct{}),
		ackCh:           make(chan struct{}),
		doneCh:          make(chan struct{}),
	}
}

func (b *ptydBackend) SetCallbacks(onRingJump func(start, end uint64), onSubmit func(ptycore.SubmissionStatus)) {
	b.mu.Lock()
	b.onRingJump = onRingJump
	b.onSubmit = onSubmit
	b.mu.Unlock()
}

func (b *ptydBackend) startStream(fromOffset uint64) error {
	b.mu.Lock()
	b.lastOffset = fromOffset
	b.streaming = true
	conn := b.conn
	b.mu.Unlock()
	if conn == nil {
		return os.ErrClosed
	}
	return b.writeJSON(conn, ptyproto.FrameAttachStream, ptyproto.AttachReq{FromOffset: fromOffset})
}

func (b *ptydBackend) writeFrame(conn net.Conn, typ byte, flags uint16, payload []byte) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := ptyproto.WriteFrame(conn, typ, flags, payload)
	_ = conn.SetWriteDeadline(time.Time{})
	return err
}

func (b *ptydBackend) writeJSON(conn net.Conn, typ byte, v any) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := ptyproto.WriteJSON(conn, typ, v)
	_ = conn.SetWriteDeadline(time.Time{})
	return err
}

func (b *ptydBackend) readLoop() {
	defer func() {
		b.failWaiters(os.ErrClosed)
		if !b.isDetached() {
			b.markExited(-1)
		} else {
			b.closeChunks()
		}
		close(b.doneCh)
	}()
	for {
		b.mu.Lock()
		conn := b.conn
		b.mu.Unlock()
		if conn == nil {
			return
		}
		br := bufio.NewReaderSize(conn, 64*1024)
		for {
			f, err := ptyproto.ReadFrame(br)
			if err != nil {
				_ = conn.Close()
				break
			}
			b.handleFrame(f)
		}
		b.failWaiters(os.ErrClosed)
		if b.stopping.Load() || b.isTerminal() {
			return
		}
		if !b.reconnect() {
			b.markExited(-1)
			return
		}
	}
}

func (b *ptydBackend) isDetached() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.detached
}

func (b *ptydBackend) isTerminal() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.detached || b.exited || b.closed
}

func (b *ptydBackend) reconnect() bool {
	delay := 50 * time.Millisecond
	for range 8 {
		if b.stopping.Load() || b.isTerminal() {
			return false
		}
		timer := time.NewTimer(delay)
		select {
		case <-b.stopCtx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
		delay = min(delay*2, 2*time.Second)
		ctx, cancel := context.WithTimeout(b.stopCtx, 2*time.Second)
		conn, welcome, _, err := dialAndHello(ctx, b.socketPath)
		cancel()
		if err != nil {
			continue
		}
		b.mu.Lock()
		if b.detached || b.closed {
			b.mu.Unlock()
			_ = conn.Close()
			return false
		}
		from := b.lastOffset
		streaming := b.streaming
		b.mu.Unlock()
		if streaming {
			if err := b.writeJSON(conn, ptyproto.FrameAttachStream, ptyproto.AttachReq{FromOffset: from}); err != nil {
				_ = conn.Close()
				continue
			}
		}
		b.mu.Lock()
		if b.detached || b.closed {
			b.mu.Unlock()
			_ = conn.Close()
			return false
		}
		b.conn = conn
		b.mu.Unlock()
		if !streaming && welcome.Exited {
			b.markExited(welcome.ExitCode)
		}
		return true
	}
	return false
}

func (b *ptydBackend) handleFrame(f ptyproto.Frame) {
	switch f.Type {
	case ptyproto.FrameAttachAck:
		var ack ptyproto.AttachAck
		if err := ptyproto.DecodeJSON(f.Payload, &ack); err != nil {
			return
		}
		b.mu.Lock()
		jumped := ack.Start > b.lastOffset
		if jumped {
			b.lastOffset = ack.Start
		}
		onJump := b.onRingJump
		b.mu.Unlock()
		if jumped && onJump != nil {
			onJump(ack.Start, ack.End)
		}
	case ptyproto.FrameOutput:
		off, data, err := ptyproto.DecodeOutput(f.Payload)
		if err != nil || len(data) == 0 {
			return
		}
		b.mu.Lock()
		exited := b.exited
		if end := off + uint64(len(data)); end > b.lastOffset {
			b.lastOffset = end
		}
		b.mu.Unlock()
		if !exited && !b.stopping.Load() {
			select {
			case b.chunkCh <- outputChunk{offset: off, data: data}:
			case <-b.stopCtx.Done():
			}
		}
	case ptyproto.FrameSnapshotResp:
		reqID, start, end, data, err := ptyproto.DecodeSnapshotResp(f.Payload)
		if err != nil {
			return
		}
		b.mu.Lock()
		ch := b.snapshotWaiters[reqID]
		delete(b.snapshotWaiters, reqID)
		b.mu.Unlock()
		if ch != nil {
			ch <- snapshotResult{data: data, start: start, end: end, ok: f.Flags&ptyproto.SnapshotFlagOK != 0}
		}
	case ptyproto.FrameInputAck:
		var ack ptyproto.InputAck
		if err := ptyproto.DecodeJSON(f.Payload, &ack); err != nil {
			return
		}
		b.mu.Lock()
		ch := b.inputWaiters[ack.Seq]
		delete(b.inputWaiters, ack.Seq)
		b.mu.Unlock()
		if ch != nil {
			ch <- ack
		}
	case ptyproto.FrameSubmitResp:
		var resp ptyproto.SubmitResp
		if err := ptyproto.DecodeJSON(f.Payload, &resp); err != nil {
			return
		}
		if resp.ReqID == 0 {
			b.mu.Lock()
			onSub := b.onSubmit
			b.mu.Unlock()
			if onSub != nil {
				onSub(resp.Status)
			}
			return
		}
		b.mu.Lock()
		ch := b.submitWaiters[resp.ReqID]
		delete(b.submitWaiters, resp.ReqID)
		b.mu.Unlock()
		if ch != nil {
			ch <- resp
		}
	case ptyproto.FrameExited:
		var ev ptyproto.ExitedEvent
		if err := ptyproto.DecodeJSON(f.Payload, &ev); err == nil {
			b.markExited(ev.ExitCode)
		}
	case ptyproto.FrameDetachAck:
		b.detachSig.Do(func() { close(b.detachCh) })
	case ptyproto.FrameAck:
		b.ackSig.Do(func() { close(b.ackCh) })
	}
}

func (b *ptydBackend) markExited(code int) {
	b.mu.Lock()
	if !b.exited {
		b.exited = true
		b.exitCode = code
	}
	b.mu.Unlock()
	b.closeChunks()
	b.exitOnce.Do(func() { close(b.exitCh) })
}

func (b *ptydBackend) failWaiters(err error) {
	b.mu.Lock()
	snaps, inputs, submits := b.snapshotWaiters, b.inputWaiters, b.submitWaiters
	b.snapshotWaiters = make(map[uint32]chan snapshotResult)
	b.inputWaiters = make(map[uint32]chan ptyproto.InputAck)
	b.submitWaiters = make(map[uint32]chan ptyproto.SubmitResp)
	b.mu.Unlock()
	for _, ch := range snaps {
		ch <- snapshotResult{err: err}
	}
	for _, ch := range inputs {
		ch <- ptyproto.InputAck{Error: err.Error()}
	}
	for _, ch := range submits {
		ch <- ptyproto.SubmitResp{Error: err.Error()}
	}
}
