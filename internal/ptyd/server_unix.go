//go:build linux || darwin

package ptyd

import (
	"maps"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

const streamChunkBytes = 64 * 1024

type outItem struct {
	typ     byte
	flags   uint16
	payload []byte
	jsonVal any
	flushCh chan struct{}
}

type masterConn struct {
	conn     net.Conn
	pid      int
	identity runtime.Identity

	sendCh    chan outItem
	outWake   chan struct{}
	closeOnce sync.Once
	closed    chan struct{}
	closing   atomic.Bool

	streamMu   sync.Mutex
	streaming  bool
	sentOffset uint64
}

func newMasterConn(conn net.Conn, pid int, identity runtime.Identity) *masterConn {
	return &masterConn{
		conn:     conn,
		pid:      pid,
		identity: identity,
		sendCh:   make(chan outItem, 128),
		outWake:  make(chan struct{}, 1),
		closed:   make(chan struct{}),
	}
}

func (m *masterConn) close() {
	m.closeOnce.Do(func() {
		m.closing.Store(true)
		close(m.closed)
		_ = m.conn.Close()
	})
}

func (m *masterConn) isStreaming() bool {
	m.streamMu.Lock()
	defer m.streamMu.Unlock()
	return m.streaming
}

func (m *masterConn) wakeOutput() {
	select {
	case m.outWake <- struct{}{}:
	default:
	}
}

func (m *masterConn) enqueueJSON(typ byte, v any) bool {
	select {
	case m.sendCh <- outItem{typ: typ, jsonVal: v}:
		return true
	case <-m.closed:
		return false
	default:
		// Control queue saturated: drop slow master without blocking PTY.
		m.close()
		return false
	}
}

func (m *masterConn) enqueueRaw(typ byte, flags uint16, payload []byte) bool {
	select {
	case m.sendCh <- outItem{typ: typ, flags: flags, payload: payload}:
		return true
	case <-m.closed:
		return false
	default:
		m.close()
		return false
	}
}

func (m *masterConn) enqueueSyncJSON(typ byte, v any, timeout time.Duration) {
	done := make(chan struct{})
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case m.sendCh <- outItem{typ: typ, jsonVal: v, flushCh: done}:
	case <-m.closed:
		return
	case <-timer.C:
		return
	}
	select {
	case <-done:
	case <-m.closed:
	case <-timer.C:
	}
}

func (d *Daemon) acceptLoop() {
	for {
		conn, err := d.listener.Accept()
		if err != nil {
			return
		}
		select {
		case d.acceptSem <- struct{}{}:
			go func() {
				defer func() { <-d.acceptSem }()
				d.handleConn(conn)
			}()
		default:
			_ = conn.Close()
		}
	}
}

func (d *Daemon) handleConn(conn net.Conn) {
	peerPID, peerID, ok := d.authorizePeer(conn)
	if !ok {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	f, err := ptyproto.ReadFrameLimit(conn, ptyproto.MaxHelloFramePayload)
	if err != nil || f.Type != ptyproto.FrameHello {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	var hello ptyproto.HelloReq
	if err := ptyproto.DecodeJSON(f.Payload, &hello); err != nil || hello.Version != ptyproto.Version1 {
		_ = conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
		_ = ptyproto.WriteJSON(conn, ptyproto.FrameError, ptyproto.ErrorResp{
			Code: ptyproto.ErrCodeBadVersion, Message: "unsupported protocol version",
		})
		_ = conn.Close()
		return
	}
	switch hello.Role {
	case ptyproto.RoleCleanup:
		d.handleCleanupConn(conn)
		return
	case ptyproto.RoleController:
	default:
		_ = conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
		_ = ptyproto.WriteJSON(conn, ptyproto.FrameError, ptyproto.ErrorResp{
			Code: ptyproto.ErrCodeInvalid, Message: "unsupported role",
		})
		_ = conn.Close()
		return
	}
	m := newMasterConn(conn, peerPID, peerID)
	if !d.claimMaster(m) {
		_ = conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
		_ = ptyproto.WriteJSON(conn, ptyproto.FrameError, ptyproto.ErrorResp{
			Code: ptyproto.ErrCodeBusy, Message: "another webmux serve controls this ptyd",
		})
		_ = conn.Close()
		return
	}
	defer d.releaseMaster(m)
	go d.writerLoop(m)
	d.readerLoop(m)
}

func (d *Daemon) handleCleanupConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	d.mu.Lock()
	busy := d.shuttingDown || d.hasLiveMasterLocked()
	d.mu.Unlock()
	if busy {
		_ = conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
		_ = ptyproto.WriteJSON(conn, ptyproto.FrameError, ptyproto.ErrorResp{
			Code: ptyproto.ErrCodeBusy, Message: "another webmux serve controls this ptyd",
		})
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
	if err := ptyproto.WriteJSON(conn, ptyproto.FrameAck, ptyproto.AckResp{OK: true}); err != nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Time{})
	for {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		f, err := ptyproto.ReadFrameLimit(conn, ptyproto.MaxControlFramePayload)
		if err != nil {
			return
		}
		switch f.Type {
		case ptyproto.FrameClose:
			d.hangupAndCleanup()
			select {
			case <-d.childDone:
			case <-time.After(8 * time.Second):
				d.forceKill()
			}
		case ptyproto.FrameForceKill:
			d.forceKill()
		case ptyproto.FrameRemove:
			_ = d.listener.Close()
			ptyproto.RemoveFiles(d.spec.SocketPath, d.spec.PIDPath)
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_ = ptyproto.WriteJSON(conn, ptyproto.FrameAck, ptyproto.AckResp{OK: true})
			go d.Shutdown(true)
			return
		}
	}
}

func (d *Daemon) hasLiveMasterLocked() bool {
	cur := d.master
	if cur == nil || cur.closing.Load() {
		return false
	}
	if live, err := runtime.ProcessIdentity(cur.pid); err == nil && live == cur.identity {
		return true
	}
	cur.close()
	d.master = nil
	return false
}

func (d *Daemon) claimMaster(m *masterConn) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shuttingDown || d.hasLiveMasterLocked() {
		return false
	}
	d.master = m
	d.hadFirstHandshake = true
	if d.handshakeTimer != nil {
		d.handshakeTimer.Stop()
		d.handshakeTimer = nil
	}
	if d.retentionTimer != nil {
		d.retentionTimer.Stop()
		d.retentionTimer = nil
	}
	// Enqueue Welcome while holding d.mu so FrameWelcome is always the first
	// frame in m.sendCh, strictly ahead of any FrameExited from waitLoop.
	m.enqueueJSON(ptyproto.FrameWelcome, d.welcomeSnapshotLocked())
	return true
}

func (d *Daemon) releaseMaster(m *masterConn) {
	m.close()
	d.mu.Lock()
	if d.master == m {
		d.master = nil
		if d.exited {
			d.startRetentionLocked()
		}
	}
	d.mu.Unlock()
}

func (d *Daemon) welcomeSnapshotLocked() ptyproto.WelcomeResp {
	start, end := d.ring.Range()
	sc := d.sideChannel
	sc.Labels = maps.Clone(sc.Labels)
	resp := ptyproto.WelcomeResp{
		Version:          ptyproto.Version1,
		ID:               d.spec.ID,
		Generation:       d.spec.Generation,
		Kind:             d.spec.Kind,
		Cwd:              d.spec.Cwd,
		Argv:             append([]string(nil), d.spec.Argv...),
		ConfigID:         d.spec.ConfigID,
		CreatedAtUnix:    d.spec.CreatedAtUnix,
		LastActiveAtUnix: d.lastActiveAt.UnixMilli(),
		Cols:             d.cols,
		Rows:             d.rows,
		PtydPID:          os.Getpid(),
		ChildPID:         d.childPID,
		ChildIdentity:    d.childID,
		ProgramStatus:    d.spec.ProgramStatus,
		AttentionPolicy:  d.spec.AttentionPolicy,
		SubmitDelayMs:    d.spec.SubmitDelayMs,
		EverAttached:     d.everAttached,
		RingStart:        start,
		RingEnd:          end,
		Exited:           d.exited,
		ExitCode:         d.exitCode,
		SideChannel:      sc,
		Submissions:      d.submissions.Snapshot(time.Now()),
	}
	if d.exited {
		resp.ExitedAtUnix = d.exitedAt.UnixMilli()
	}
	return resp
}

func (d *Daemon) writerLoop(m *masterConn) {
	defer m.close()
	outBuf := make([]byte, ptyproto.HeaderSize+8+streamChunkBytes)
	writeOne := func(item outItem) bool {
		_ = m.conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
		var err error
		if item.jsonVal != nil {
			err = ptyproto.WriteJSON(m.conn, item.typ, item.jsonVal)
		} else {
			err = ptyproto.WriteFrame(m.conn, item.typ, item.flags, item.payload)
		}
		if item.flushCh != nil {
			close(item.flushCh)
		}
		return err == nil
	}
	var pendingExit *outItem
	drainStream := func() bool {
		for {
			m.streamMu.Lock()
			streaming := m.streaming
			offset := m.sentOffset
			m.streamMu.Unlock()
			if !streaming {
				return true
			}
			n, _, end, ok := d.ring.SliceInto(outBuf[ptyproto.HeaderSize+8:], offset, streamChunkBytes)
			if !ok {
				// Master fell behind the ring buffer: disconnect so it can
				// reconnect and resync without stalling PTY reads.
				return false
			}
			if n == 0 {
				return true
			}
			ptyproto.FillOutputHeader(outBuf[:ptyproto.HeaderSize+8], offset, n)
			_ = m.conn.SetWriteDeadline(time.Now().Add(d.opts.WriteTimeout))
			if _, err := m.conn.Write(outBuf[:ptyproto.HeaderSize+8+n]); err != nil {
				return false
			}
			m.streamMu.Lock()
			m.sentOffset = offset + uint64(n)
			more := m.sentOffset < end
			m.streamMu.Unlock()
			// Prioritize control frames between chunks, but defer FrameExited
			// until the entire buffered stream has drained.
			select {
			case item := <-m.sendCh:
				if item.typ == ptyproto.FrameExited {
					cp := item
					pendingExit = &cp
				} else if !writeOne(item) {
					return false
				}
			default:
			}
			if !more {
				return true
			}
		}
	}
	flushPendingExit := func() bool {
		if pendingExit == nil {
			return true
		}
		item := *pendingExit
		pendingExit = nil
		return writeOne(item)
	}
	for {
		select {
		case <-m.closed:
			return
		case item := <-m.sendCh:
			if item.typ == ptyproto.FrameExited {
				cp := item
				pendingExit = &cp
				if !drainStream() || !flushPendingExit() {
					return
				}
				continue
			}
			if !writeOne(item) {
				return
			}
		case <-m.outWake:
			if !drainStream() || !flushPendingExit() {
				return
			}
		}
	}
}
