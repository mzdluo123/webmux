//go:build linux || darwin

package session

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
)

func (b *ptydBackend) ChildPID() int { return b.childPID }
func (b *ptydBackend) HostPID() int  { return b.ptydPID }

func (b *ptydBackend) currentConn() (net.Conn, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil || b.detached || b.closed {
		return nil, os.ErrClosed
	}
	return b.conn, nil
}

func (b *ptydBackend) Resize(cols, rows uint16) error {
	conn, err := b.currentConn()
	if err != nil {
		return err
	}
	return b.writeJSON(conn, ptyproto.FrameResize, ptyproto.ResizeReq{Cols: cols, Rows: rows})
}

func (b *ptydBackend) Repaint() error {
	conn, err := b.currentConn()
	if err != nil {
		return err
	}
	return b.writeFrame(conn, ptyproto.FrameRepaint, 0, nil)
}

func (b *ptydBackend) Write(ctx context.Context, p []byte) (int, error) {
	b.mu.Lock()
	if b.conn == nil || b.detached || b.closed {
		b.mu.Unlock()
		return 0, os.ErrClosed
	}
	b.nextSeq++
	seq := b.nextSeq
	ch := make(chan ptyproto.InputAck, 1)
	b.inputWaiters[seq] = ch
	conn := b.conn
	b.mu.Unlock()

	if err := b.writeFrame(conn, ptyproto.FrameInput, 0, ptyproto.EncodeInput(seq, p)); err != nil {
		b.mu.Lock()
		delete(b.inputWaiters, seq)
		b.mu.Unlock()
		return 0, err
	}
	select {
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.inputWaiters, seq)
		b.mu.Unlock()
		return 0, ctx.Err()
	case ack := <-ch:
		if ack.Error != "" {
			return ack.Written, errors.New(ack.Error)
		}
		return ack.Written, nil
	}
}

func (b *ptydBackend) Submit(ctx context.Context, id, client, generation string, delay time.Duration, body, submit []byte) (ptycore.SubmissionStatus, error) {
	b.mu.Lock()
	if b.conn == nil || b.detached || b.closed {
		b.mu.Unlock()
		return ptycore.SubmissionStatus{ID: id, State: ptycore.SubmissionFailed, Error: "write"}, os.ErrClosed
	}
	b.nextSeq++
	reqID := b.nextSeq
	ch := make(chan ptyproto.SubmitResp, 1)
	b.submitWaiters[reqID] = ch
	conn := b.conn
	b.mu.Unlock()

	req := ptyproto.SubmitReq{
		ReqID: reqID, ID: id, Client: client, Generation: generation,
		DelayMs: delay.Milliseconds(), Body: body, Submit: submit,
	}
	if err := b.writeJSON(conn, ptyproto.FrameSubmitReq, req); err != nil {
		b.mu.Lock()
		delete(b.submitWaiters, reqID)
		b.mu.Unlock()
		return ptycore.SubmissionStatus{ID: id, State: ptycore.SubmissionFailed, Error: "write"}, err
	}
	select {
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.submitWaiters, reqID)
		b.mu.Unlock()
		return ptycore.SubmissionStatus{ID: id, State: ptycore.SubmissionFailed, Error: "write"}, ctx.Err()
	case resp := <-ch:
		if resp.Error != "" {
			return ptycore.SubmissionStatus{ID: id, State: ptycore.SubmissionFailed, Error: "write"}, errors.New(resp.Error)
		}
		return resp.Status, nil
	}
}

func (b *ptydBackend) Snapshot(ctx context.Context, fromOffset uint64, wantAppend bool, maxBytes int) ([]byte, uint64, uint64, bool, error) {
	b.mu.Lock()
	if b.conn == nil || b.detached || b.closed {
		b.mu.Unlock()
		return nil, 0, 0, false, os.ErrClosed
	}
	b.nextSeq++
	reqID := b.nextSeq
	ch := make(chan snapshotResult, 1)
	b.snapshotWaiters[reqID] = ch
	conn := b.conn
	b.mu.Unlock()

	req := ptyproto.SnapshotReq{ReqID: reqID, FromOffset: fromOffset, WantAppend: wantAppend, MaxBytes: maxBytes}
	if err := b.writeJSON(conn, ptyproto.FrameSnapshotReq, req); err != nil {
		b.mu.Lock()
		delete(b.snapshotWaiters, reqID)
		b.mu.Unlock()
		return nil, 0, 0, false, err
	}
	select {
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.snapshotWaiters, reqID)
		b.mu.Unlock()
		return nil, 0, 0, false, ctx.Err()
	case res := <-ch:
		return res.data, res.start, res.end, res.ok, res.err
	}
}

func (b *ptydBackend) Hangup() {
	if conn, err := b.currentConn(); err == nil {
		_ = b.writeFrame(conn, ptyproto.FrameClose, 0, nil)
	}
}

func (b *ptydBackend) Cleanup() {
	select {
	case <-b.exitCh:
	case <-b.doneCh:
	}
}

func (b *ptydBackend) ForceKill() {
	if conn, err := b.currentConn(); err == nil {
		_ = b.writeFrame(conn, ptyproto.FrameForceKill, 0, nil)
	}
}

func (b *ptydBackend) Detach(ctx context.Context) error {
	b.mu.Lock()
	if b.detached {
		b.mu.Unlock()
		return nil
	}
	b.detached = true
	conn := b.conn
	b.mu.Unlock()
	if conn != nil {
		if err := b.writeFrame(conn, ptyproto.FrameDetach, 0, nil); err == nil {
			select {
			case <-b.detachCh:
			case <-b.doneCh:
			case <-ctx.Done():
			}
		}
	}
	b.stopping.Store(true)
	b.stopCancel()
	if conn != nil {
		_ = conn.Close()
	}
	return nil
}

func (b *ptydBackend) Remove(ctx context.Context) error {
	b.mu.Lock()
	conn := b.conn
	b.closed = true
	b.mu.Unlock()
	if conn != nil {
		if err := b.writeFrame(conn, ptyproto.FrameRemove, 0, nil); err == nil {
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			select {
			case <-b.ackCh:
			case <-b.doneCh:
			case <-ctx.Done():
			case <-timer.C:
			}
		}
		b.stopping.Store(true)
		b.stopCancel()
		_ = conn.Close()
		return nil
	}
	b.stopping.Store(true)
	b.stopCancel()
	ptyproto.CleanStale(b.socketPath, b.pidPath)
	return nil
}

func (b *ptydBackend) ExitCh() <-chan struct{} { return b.exitCh }

func (b *ptydBackend) ExitCode() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.exitCode
}

func (b *ptydBackend) Wait() int {
	<-b.exitCh
	return b.ExitCode()
}

func (b *ptydBackend) CloseStream() error {
	b.stopping.Store(true)
	b.stopCancel()
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}

func (b *ptydBackend) ReadChunk() (uint64, []byte, error) {
	ch, ok := <-b.chunkCh
	if !ok {
		return 0, nil, io.EOF
	}
	return ch.offset, ch.data, nil
}

func (b *ptydBackend) SyncMeta(patch any) {
	p, ok := patch.(ptyproto.MetaPatch)
	if !ok {
		return
	}
	if conn, err := b.currentConn(); err == nil {
		_ = b.writeJSON(conn, ptyproto.FrameUpdateMeta, p)
	}
}
