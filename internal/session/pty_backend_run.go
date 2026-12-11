package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

type recentChunk struct {
	offset uint64
	data   []byte
}

const maxRecentTailBytes = 512 * 1024

func (r *run) appendRecentLocked(offset uint64, data []byte) {
	if len(data) == 0 || r.attachingCount.Load() == 0 {
		return
	}
	r.recentTail = append(r.recentTail, recentChunk{offset: offset, data: data})
	r.recentBytes += len(data)
	for len(r.recentTail) > 1 && r.recentBytes > maxRecentTailBytes {
		r.recentBytes -= len(r.recentTail[0].data)
		r.recentTail[0] = recentChunk{}
		r.recentTail = r.recentTail[1:]
	}
}

func (r *run) clearRecentLocked() {
	clear(r.recentTail)
	r.recentTail = nil
	r.recentBytes = 0
}

// tailAfterLocked returns all contiguous bytes strictly after `after` up to
// r.ringEnd. When after >= r.ringEnd it returns (nil, true); when a gap exists
// (e.g. a burst overflowed maxRecentTailBytes during Snapshot) it returns
// (nil, false) so the caller can recover without silent data loss.
func (r *run) tailAfterLocked(after uint64) ([]byte, bool) {
	if after >= r.ringEnd {
		return nil, true
	}
	if len(r.recentTail) == 0 {
		return nil, false
	}
	cursor := after
	var out []byte
	for _, ch := range r.recentTail {
		end := ch.offset + uint64(len(ch.data))
		if end <= cursor {
			continue
		}
		if ch.offset > cursor {
			return nil, false
		}
		out = append(out, ch.data[cursor-ch.offset:]...)
		cursor = end
	}
	if cursor < r.ringEnd {
		return nil, false
	}
	return out, true
}

func newBackendRun(backend runBackend, startOff, endOff uint64) *run {
	r := &run{
		backend:     backend,
		ringStart:   startOff,
		ringEnd:     endOff,
		inputGate:   make(chan struct{}, 1),
		replyWake:   make(chan struct{}, 1),
		done:        make(chan struct{}),
		readerDone:  make(chan struct{}),
		cleanupDone: make(chan struct{}),
		repliesDone: make(chan struct{}),
	}
	r.lifetime, r.endLifetime = context.WithCancel(context.Background())
	r.inputGate <- struct{}{}
	return r
}

func (s *Session) wireBackendCallbacks(r *run) {
	if r == nil || r.backend == nil {
		return
	}
	r.backend.SetCallbacks(func(start, end uint64) {
		s.mu.Lock()
		if s.run == r {
			if start > r.ringStart {
				r.ringStart = start
			}
			if end > r.ringEnd {
				r.ringEnd = end
			}
			r.clearRecentLocked()
		}
		s.mu.Unlock()
	}, func(coreStatus ptycore.SubmissionStatus) {
		status := SubmissionStatus{
			ID:    coreStatus.ID,
			State: SubmissionState(coreStatus.State),
			Error: coreStatus.Error,
		}
		s.mu.Lock()
		if rec := s.submissions.get(status.ID, time.Now()); rec != nil {
			rec.status = status
			s.notifyClientLocked(rec)
			rec.watchers = nil
		}
		s.mu.Unlock()
	})
}

func launchSidecarRun(id, cwd, name string, argv []string, cols, rows uint16, options startOptions) (*run, string, error) {
	ptyDir, err := runtime.PTYDir(options.stateDir, os.Getenv)
	if err != nil {
		return nil, "", err
	}
	var raw [8]byte
	if _, err = rand.Read(raw[:]); err != nil {
		return nil, "", err
	}
	generation := hex.EncodeToString(raw[:])
	sockPath, pidPath := runtime.PTYSocketPath(ptyDir, id)
	env := sessionEnvWithVersion(os.Environ(), id, options.agentProtocol, options.env, options.terminalVersion, options.serverEnv)
	spec := ptyproto.LaunchSpec{
		ID:              id,
		Generation:      generation,
		Kind:            ptyproto.KindOrdinary,
		Cwd:             cwd,
		Argv:            append([]string(nil), argv...),
		Env:             env,
		ConfigID:        options.configID,
		Name:            name,
		Cols:            cols,
		Rows:            rows,
		ScrollbackBytes: options.capacity,
		SocketPath:      sockPath,
		PIDPath:         pidPath,
		ProgramStatus:   options.programStatus,
		AttentionPolicy: ptyproto.AttentionPolicy{
			Mode:          string(options.attentionPolicy.Mode),
			ProgramStatus: options.attentionPolicy.ProgramStatus,
			AgentProtocol: options.attentionPolicy.AgentProtocol,
			Notify:        options.attentionPolicy.Notify,
			Bell:          options.attentionPolicy.Bell,
			DoneDelayMs:   options.attentionPolicy.DoneDelay.Milliseconds(),
			MinTurnMs:     options.attentionPolicy.MinTurn.Milliseconds(),
		},
		SubmitDelayMs: options.submitDelay.Milliseconds(),
		CreatedAtUnix: time.Now().UnixMilli(),
	}
	backend, welcome, err := spawnSidecar(spec, options.executable, options.stateDir)
	if err != nil {
		return nil, "", err
	}
	if err := backend.startStream(0); err != nil {
		_ = backend.Remove(context.Background())
		return nil, "", err
	}
	r := newBackendRun(backend, welcome.RingStart, 0)
	return r, generation, nil
}

func (s *Session) readBackend(r *run) {
	for {
		off, p, err := r.backend.ReadChunk()
		if len(p) > 0 {
			var sharedMsg Message
			if s.subCount.Load() > 0 {
				sharedMsg = outputMessage(p)
			}
			s.mu.Lock()
			end := off + uint64(len(p))
			if end > r.ringEnd {
				r.ringEnd = end
			}
			if capBytes := uint64(s.options.capacity); capBytes > 0 && r.ringEnd > capBytes {
				if minStart := r.ringEnd - capBytes; minStart > r.ringStart {
					r.ringStart = minStart
				}
			}
			r.appendRecentLocked(off, p)
			s.osc.Feed(p, s.signals)
			reports := s.preview.ColorSchemeReports()
			s.info.Preview = s.preview.FeedThrottled(p)
			s.info.LastActiveAt = time.Now()
			s.info.Status = s.outputStatusLocked()
			s.scheduleSideSyncLocked(false)
			if len(s.subs) > 0 {
				for sub := range s.subs {
					if sub.skipUntil == 0 || off >= sub.skipUntil {
						sub.skipUntil = 0
						if len(sharedMsg.Frame) == 0 {
							sharedMsg = outputMessage(p)
						}
						s.sendLocked(sub, sharedMsg)
						continue
					}
					if end <= sub.skipUntil {
						continue
					}
					trimmed := p[sub.skipUntil-off:]
					sub.skipUntil = 0
					s.sendLocked(sub, outputMessage(trimmed))
				}
				if s.preview.ColorSchemeReports() != reports {
					s.broadcastLocked(s.controlLocked())
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) waitBackend(r *run) {
	exitCh := r.backend.ExitCh()
	select {
	case <-exitCh:
		// Wait briefly for the Sidecar output stream to drain final bytes.
		drain := time.NewTimer(time.Second)
		select {
		case <-r.readerDone:
			drain.Stop()
		case <-drain.C:
			_ = r.backend.CloseStream()
			<-r.readerDone
		}
	case <-r.readerDone:
		s.mu.Lock()
		detached := r.detached
		s.mu.Unlock()
		if detached {
			s.stopBackendTimers()
			r.markCleanupDone()
			r.endLifetime()
			close(r.done)
			<-r.repliesDone
			return
		}
		<-exitCh
	}
	code := r.backend.ExitCode()
	r.markCleanupDone()
	s.mu.Lock()
	if r.detached {
		s.stopBackendTimersLocked()
		s.mu.Unlock()
		r.endLifetime()
		close(r.done)
		<-r.repliesDone
		return
	}
	s.stopBackendTimersLocked()
	s.info.Status = StatusExited
	s.info.Attention = nil
	if !r.killed {
		s.info.Unread = true
	}
	if s.preview.Dirty() {
		s.info.Preview = s.preview.Refresh(true)
	}
	s.program = nil
	s.identity = Identity{}
	s.info.ReportedCwd = nil
	s.info.ExitCode = &code
	s.broadcastLocked(s.stateLocked())
	s.broadcastLocked(exitMessage(code))
	r.endLifetime()
	close(r.done)
	if !s.shell {
		close(s.done)
	}
	s.mu.Unlock()
	<-r.repliesDone
	slog.Info("session exited", "id", s.info.ID, "exitCode", code)
}

func (s *Session) stopBackendTimers() {
	s.mu.Lock()
	s.stopBackendTimersLocked()
	s.mu.Unlock()
}

func (s *Session) stopBackendTimersLocked() {
	if s.repaintTimer != nil {
		s.repaintTimer.Stop()
		s.repaintTimer = nil
	}
	if s.sideSyncTimer != nil {
		s.sideSyncTimer.Stop()
		s.sideSyncTimer = nil
	}
	s.cancelControlGraceLocked()
	s.cancelPendingAttentionLocked()
}
