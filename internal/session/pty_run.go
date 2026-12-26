package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// run is one PTY process of a session: its output ring, generation, input
// gate, reader, reply loop and exit flow. An ordinary session has exactly one
// run; a shell starts a new run, under a new generation, after the previous
// one ended.
type run struct {
	cmd      *exec.Cmd
	terminal ptyHandle
	ring     *RingBuffer
	backend  runBackend
	surface  *surfaceHost // optional, owned by Session.mu
	// ringStart and ringEnd mirror the Sidecar ring offsets under Session.mu
	// so light queries (e.g. waitQuiet) never perform socket I/O under mu.
	ringStart uint64
	ringEnd   uint64
	// recentTail retains a small bounded window of recently received Sidecar
	// chunks (under Session.mu) only while attachingCount > 0 so lock-free
	// Snapshot pulls can stitch any bytes that arrived while Session.mu was
	// released without gaps, duplicates, or steady-state RAM overhead.
	attachingCount atomic.Int32
	recentTail     []recentChunk
	recentBytes    int
	// detaching is set during graceful detach shutdown so Session.Detach does
	// not clear the persisted controller in ptyd.
	detaching bool
	detached  bool
	// inputGate serializes PTY input; replyWake wakes the reply loop.
	inputGate chan struct{}
	replyWake chan struct{}
	// lifetime ends when the process exits; it cancels pending replies.
	lifetime    context.Context
	endLifetime context.CancelFunc
	// done closes once exit (or the moved message) is published, after the
	// process group is cleaned up and the PTY drained.
	done        chan struct{}
	readerDone  chan struct{}
	cleanupDone chan struct{}
	repliesDone chan struct{}
	closeOnce   sync.Once
	cleanupOnce sync.Once
	// attached is set under Session.mu after this run gets its first client.
	attached bool
	// moved and killed are owned by Session.mu. moved: EndRun ends the run
	// for a switch, so subscribers get Moved instead of an exit. killed: the
	// run ended through Session.Close, which is not a natural exit.
	moved  bool
	killed bool
}

// launchRun starts argv on a new PTY of the given grid. It runs fork/exec,
// so callers never hold Session.mu around it.
func launchRun(id, cwd string, argv []string, cols, rows uint16, options startOptions) (*run, string, error) {
	ring, err := NewRingBuffer(options.capacity)
	if err != nil {
		return nil, "", err
	}
	env := sessionEnvWithVersion(os.Environ(), id, options.agentProtocol, options.env, options.terminalVersion, options.serverEnv)
	cmd, term, err := startRunTerminal(id, cwd, argv, env, cols, rows)
	if err != nil {
		return nil, "", err
	}
	var raw [8]byte
	if _, err = rand.Read(raw[:]); err != nil {
		_ = term.Close()
		abortRunTerminal(cmd, term, id)
		return nil, "", err
	}
	r := &run{
		cmd:         cmd,
		terminal:    term,
		ring:        ring,
		inputGate:   make(chan struct{}, 1),
		replyWake:   make(chan struct{}, 1),
		done:        make(chan struct{}),
		readerDone:  make(chan struct{}),
		cleanupDone: make(chan struct{}),
		repliesDone: make(chan struct{}),
	}
	r.lifetime, r.endLifetime = context.WithCancel(context.Background())
	r.inputGate <- struct{}{}
	return r, hex.EncodeToString(raw[:]), nil
}

// installRunLocked makes r the current run. Run-scoped terminal state starts
// fresh: offsets, replies and status signals belong to one generation.
func (s *Session) installRunLocked(r *run, generation string) {
	s.run = r
	s.info.Generation = generation
	s.info.Status = StatusRunning
	s.info.LastActiveAt = time.Now()
	s.wireBackendCallbacks(r)
}

// startRun begins the run's reader, reply loop and exit flow.
func (s *Session) startRun(r *run) {
	go s.read(r)
	go s.replyLoop(r)
	go s.wait(r)
}

func (r *run) markCleanupDone() { r.cleanupOnce.Do(func() { close(r.cleanupDone) }) }

// close hangs up the run's process group and cleans up every process of the
// session in the background; cleanupDone closes when that finishes.
func (r *run) close(id string) {
	r.closeOnce.Do(func() {
		r.hangup(id)
		go func() {
			defer r.markCleanupDone()
			r.cleanup(id)
		}()
	})
}

func (r *run) ringRange() (uint64, uint64) {
	if r == nil {
		return 0, 0
	}
	if r.backend != nil {
		return r.ringStart, r.ringEnd
	}
	if r.ring == nil {
		return 0, 0
	}
	return r.ring.Range()
}

func (r *run) ended() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (s *Session) read(r *run) {
	defer close(r.readerDone)
	if r.backend != nil {
		s.readBackend(r)
		return
	}
	buf := make([]byte, 32768)
	for {
		n, err := r.terminal.Read(buf)
		if n > 0 {
			p := buf[:n]
			if r.surface != nil {
				s.readSurface(r, p)
			} else {
				var msg Message
				if s.subCount.Load() > 0 {
					msg = outputMessage(p)
				}
				s.mu.Lock()
				s.gridLocked(r, p, msg)
				s.mu.Unlock()
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) gridLocked(r *run, p []byte, msg Message) {
	r.ring.Write(p)
	s.osc.Feed(p, s.signals)
	reports := s.preview.ColorSchemeReports()
	s.info.Preview = s.preview.FeedThrottled(p)
	s.info.LastActiveAt = time.Now()
	s.info.Status = s.outputStatusLocked()
	if len(s.subs) == 0 {
		return
	}
	if len(msg.Frame) == 0 {
		msg = outputMessage(p)
	}
	s.broadcastLocked(msg)
	if s.preview.ColorSchemeReports() != reports {
		s.broadcastLocked(s.controlLocked())
	}
}

func (s *Session) wait(r *run) {
	if r.backend != nil {
		s.waitBackend(r)
		return
	}
	code := r.waitProcess()
	// Drain final PTY bytes before publishing exit.
	r.close(s.info.ID)
	<-r.cleanupDone
	drain := time.NewTimer(time.Second)
	select {
	case <-r.readerDone:
		drain.Stop()
	case <-drain.C:
		_ = r.terminal.Close()
		<-r.readerDone
	}
	_ = r.terminal.Close()
	s.mu.Lock()
	if s.repaintTimer != nil {
		s.repaintTimer.Stop()
		s.repaintTimer = nil
	}
	s.cancelPendingAttentionLocked()
	if r.moved {
		s.releaseRunLocked()
		r.endLifetime()
		close(r.done)
		s.mu.Unlock()
		<-r.repliesDone
		slog.Info("session run ended", "id", s.info.ID, "exitCode", code)
		return
	}
	if r.surface != nil {
		r.surface.finish(s.publishSurfaceLocked)
		s.discardSurfaceRepliesLocked()
	}
	s.info.Status = StatusExited
	s.info.Attention = nil
	if !r.killed {
		s.info.Unread = true
	}
	// Publish the final screen, including output throttled before exit.
	if s.preview.Dirty() {
		s.info.Preview = s.preview.Refresh(true)
	}
	s.program = nil
	s.identity = Identity{}
	// A finished program can no longer stand behind its last directory report.
	s.info.ReportedCwd = nil
	s.info.ExitCode = &code
	s.broadcastLocked(s.stateLocked())
	s.broadcastLocked(exitMessage(code))
	r.endLifetime()
	close(r.done)
	if !s.shell {
		close(s.done)
	}
	notify := s.driver != nil && !r.killed
	s.mu.Unlock()
	<-r.repliesDone
	slog.Info("session exited", "id", s.info.ID, "exitCode", code)
	if notify {
		s.driver.RunExited(code)
	}
}

// Close ends the session's processes. An ordinary session hangs up its run;
// a shell also stops its sidecars and refuses to start new ones. Neither
// calls the shell's driver: Manager.Close does that.
func (s *Session) Close() {
	if !s.shell {
		s.mu.Lock()
		r := s.run
		if r != nil {
			r.killed = true
		}
		s.mu.Unlock()
		r.close(s.info.ID)
		return
	}
	// startMu waits out a run or sidecar being forked, so none escapes.
	s.startMu.Lock()
	s.mu.Lock()
	s.closed = true
	r := s.run
	if r != nil {
		r.killed = true
	}
	sidecars := make([]*Sidecar, 0, len(s.sidecars))
	for sidecar := range s.sidecars {
		sidecars = append(sidecars, sidecar)
	}
	s.mu.Unlock()
	s.startMu.Unlock()
	if r != nil {
		r.close(s.info.ID)
	}
	for _, sidecar := range sidecars {
		sidecar.terminate()
	}
}
