//go:build linux || darwin

package ptyd

import (
	"bufio"
	"context"
	"maps"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
)

const maxMasterFrameBytes = 4 << 20

func (d *Daemon) inputLoop() {
	defer close(d.inputDone)
	for {
		select {
		case <-d.done:
			return
		case work := <-d.inputQ:
			if work.isSub {
				d.handleSubmit(work.master, work.submit)
				continue
			}
			n, werr := d.writePartsGated(work.ctx, 0, work.data)
			ack := ptyproto.InputAck{Seq: work.seq, Written: n}
			if werr != nil {
				ack.Error = werr.Error()
			}
			work.master.enqueueJSON(ptyproto.FrameInputAck, ack)
		}
	}
}

func (d *Daemon) readerLoop(m *masterConn) {
	connCtx, cancelConn := context.WithCancel(d.lifetime)
	defer cancelConn()
	br := bufio.NewReaderSize(m.conn, 64*1024)
	for {
		f, err := ptyproto.ReadFrameLimit(br, maxMasterFrameBytes)
		if err != nil {
			return
		}
		switch f.Type {
		case ptyproto.FrameAttachStream:
			var req ptyproto.AttachReq
			if err := ptyproto.DecodeJSON(f.Payload, &req); err != nil {
				continue
			}
			d.mu.Lock()
			start, end := d.ring.Range()
			from := req.FromOffset
			if from < start || from > end {
				from = start
			}
			m.streamMu.Lock()
			m.sentOffset = from
			m.streaming = true
			m.streamMu.Unlock()
			exited, code, exitedAt := d.exited, d.exitCode, d.exitedAt
			d.mu.Unlock()
			m.enqueueJSON(ptyproto.FrameAttachAck, ptyproto.AttachAck{Start: start, End: end})
			m.wakeOutput()
			if exited {
				m.enqueueJSON(ptyproto.FrameExited, ptyproto.ExitedEvent{
					ExitCode: code, ExitedAtUnix: exitedAt.UnixMilli(),
				})
			}
		case ptyproto.FrameSnapshotReq:
			var req ptyproto.SnapshotReq
			if err := ptyproto.DecodeJSON(f.Payload, &req); err != nil {
				continue
			}
			var hdr [20]byte
			var payload []byte
			var start, end uint64
			var flags uint16
			if req.WantAppend {
				var ok bool
				if payload, start, end, ok = d.ring.SinceWithPrefixAndRange(hdr[:], req.FromOffset, req.MaxBytes); ok {
					flags = ptyproto.SnapshotFlagOK
				} else {
					payload = make([]byte, 20)
				}
			} else {
				payload, start, end = d.ring.SnapshotWithPrefixAndRange(hdr[:], req.MaxBytes)
				flags = ptyproto.SnapshotFlagOK
			}
			ptyproto.FillSnapshotRespHeader(payload[:20], req.ReqID, start, end)
			m.enqueueRaw(ptyproto.FrameSnapshotResp, flags, payload)
		case ptyproto.FrameInput:
			seq, data, err := ptyproto.DecodeInput(f.Payload)
			if err != nil {
				continue
			}
			work := inputWork{master: m, ctx: connCtx, seq: seq, data: data}
			select {
			case d.inputQ <- work:
			default:
				m.enqueueJSON(ptyproto.FrameInputAck, ptyproto.InputAck{
					Seq: seq, Error: "input queue full",
				})
			}
		case ptyproto.FrameSubmitReq:
			var req ptyproto.SubmitReq
			if err := ptyproto.DecodeJSON(f.Payload, &req); err != nil {
				continue
			}
			work := inputWork{master: m, ctx: d.lifetime, isSub: true, submit: req}
			select {
			case d.inputQ <- work:
			default:
				m.enqueueJSON(ptyproto.FrameSubmitResp, ptyproto.SubmitResp{
					ReqID: req.ReqID,
					Status: ptycore.SubmissionStatus{
						ID: req.ID, State: ptycore.SubmissionFailed, Error: "queue_full",
					},
				})
			}
		case ptyproto.FrameResize:
			var req ptyproto.ResizeReq
			if err := ptyproto.DecodeJSON(f.Payload, &req); err != nil {
				continue
			}
			d.handleResize(req.Cols, req.Rows)
		case ptyproto.FrameRepaint:
			d.handleRepaint()
		case ptyproto.FrameUpdateMeta:
			var patch ptyproto.MetaPatch
			if err := ptyproto.DecodeJSON(f.Payload, &patch); err != nil {
				continue
			}
			d.mu.Lock()
			if patch.EverAttached != nil && *patch.EverAttached {
				d.everAttached = true
			}
			if patch.SideChannel != nil {
				sc := *patch.SideChannel
				sc.Labels = boundLabels(sc.Labels)
				d.sideChannel = sc
			}
			d.mu.Unlock()
		case ptyproto.FrameDetach:
			m.enqueueSyncJSON(ptyproto.FrameDetachAck, ptyproto.AckResp{OK: true}, time.Second)
			return
		case ptyproto.FrameClose:
			d.hangupAndCleanup()
		case ptyproto.FrameForceKill:
			d.forceKill()
		case ptyproto.FrameRemove:
			_ = d.listener.Close()
			ptyproto.RemoveFiles(d.spec.SocketPath, d.spec.PIDPath)
			m.enqueueSyncJSON(ptyproto.FrameAck, ptyproto.AckResp{OK: true}, time.Second)
			go d.Shutdown(true)
			return
		}
	}
}

func boundLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	if len(labels) > maxSideChannelLabels {
		return nil
	}
	total := 0
	for k, v := range labels {
		total += len(k) + len(v)
		if total > maxSideChannelLabelBytes {
			return nil
		}
	}
	return maps.Clone(labels)
}

func (d *Daemon) handleSubmit(m *masterConn, req ptyproto.SubmitReq) {
	now := time.Now()
	d.mu.Lock()
	if rec := d.submissions.Get(req.ID, now); rec != nil {
		status := rec.Status
		d.mu.Unlock()
		m.enqueueJSON(ptyproto.FrameSubmitResp, ptyproto.SubmitResp{ReqID: req.ReqID, Status: status})
		return
	}
	if req.Generation != d.spec.Generation {
		d.mu.Unlock()
		m.enqueueJSON(ptyproto.FrameSubmitResp, ptyproto.SubmitResp{
			ReqID:  req.ReqID,
			Status: ptycore.SubmissionStatus{ID: req.ID, State: ptycore.SubmissionFailed, Error: "generation"},
		})
		return
	}
	if d.exited {
		d.mu.Unlock()
		m.enqueueJSON(ptyproto.FrameSubmitResp, ptyproto.SubmitResp{
			ReqID:  req.ReqID,
			Status: ptycore.SubmissionStatus{ID: req.ID, State: ptycore.SubmissionFailed, Error: "write"},
		})
		return
	}
	rec := d.submissions.Add(req.ID, req.Client, now)
	d.mu.Unlock()

	delayMs := req.DelayMs
	if delayMs < 0 {
		delayMs = 0
	} else if delayMs > maxSubmitDelayMs {
		delayMs = maxSubmitDelayMs
	}
	delay := time.Duration(delayMs) * time.Millisecond
	written, err := d.writePartsGated(d.lifetime, delay, req.Body, req.Submit)
	status := ptycore.SubmissionStatus{ID: req.ID, State: ptycore.SubmissionWritten}
	if err != nil {
		status.State, status.Error = ptycore.SubmissionFailed, "write"
		if written > 0 {
			status.State = ptycore.SubmissionPartial
		}
	}
	d.mu.Lock()
	rec.Status = status
	curMaster := d.master
	d.mu.Unlock()
	if !m.enqueueJSON(ptyproto.FrameSubmitResp, ptyproto.SubmitResp{ReqID: req.ReqID, Status: status}) && curMaster != nil && curMaster != m {
		curMaster.enqueueJSON(ptyproto.FrameSubmitResp, ptyproto.SubmitResp{ReqID: 0, Status: status})
	}
}

func (d *Daemon) handleResize(cols, rows uint16) {
	if cols == 0 || rows == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.exited {
		return
	}
	if err := ptycore.ResizePTY(d.term, cols, rows); err == nil {
		if d.repaintTimer != nil {
			d.repaintTimer.Stop()
			d.repaintTimer = nil
		}
		d.cols, d.rows = cols, rows
	}
}

func (d *Daemon) handleRepaint() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.exited || d.repaintTimer != nil || d.cols == 0 || d.rows == 0 {
		return
	}
	pulseCols := d.cols - 1
	if pulseCols == 0 {
		pulseCols = 2
	}
	if err := ptycore.ResizePTY(d.term, pulseCols, d.rows); err != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(100*time.Millisecond, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.repaintTimer != timer || d.exited {
			return
		}
		d.repaintTimer = nil
		_ = ptycore.ResizePTY(d.term, d.cols, d.rows)
	})
	d.repaintTimer = timer
}
