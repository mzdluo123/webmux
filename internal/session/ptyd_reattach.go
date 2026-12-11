//go:build linux || darwin

package session

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

const (
	reattachSocketTimeout = 2 * time.Second
	controlGracePeriod    = 15 * time.Second
)

// ReattachAll scans the instance's runtime PTY directory and takes over every
// surviving ptyd Sidecar before HTTP/WS listeners open. Must be called only by
// the instance holding run/server.json.lock. Returns the count of reattached
// sessions.
func (m *Manager) ReattachAll(ctx context.Context) int {
	if !m.useSidecar() {
		return 0
	}
	ptyDir, err := runtime.PTYDir(m.options.StateDir, os.Getenv)
	if err != nil {
		slog.Warn("pty sidecar directory unavailable; skipping reattach", "error", err)
		return 0
	}
	entries, err := os.ReadDir(ptyDir)
	if err != nil {
		return 0
	}
	var socks []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sock") || !ptyproto.IsSocketEntry(ptyDir, entry) {
			continue
		}
		socks = append(socks, filepath.Join(ptyDir, entry.Name()))
	}
	if len(socks) == 0 {
		return 0
	}

	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	var resMu sync.Mutex
	var attached []*Session

	for _, sock := range socks {
		wg.Add(1)
		sem <- struct{}{}
		go func(sockPath string) {
			defer wg.Done()
			defer func() { <-sem }()
			s := m.reattachOne(ctx, sockPath)
			if s != nil {
				resMu.Lock()
				attached = append(attached, s)
				resMu.Unlock()
			}
		}(sock)
	}
	wg.Wait()

	m.mu.Lock()
	count := 0
	var dups []*Session
	for _, s := range attached {
		if _, dup := m.sessions[s.info.ID]; dup {
			dups = append(dups, s)
			continue
		}
		m.sessions[s.info.ID] = s
		count++
	}
	m.mu.Unlock()
	for _, dup := range dups {
		dup.detachReattachedDuplicate(ctx)
	}
	if count > 0 {
		slog.Info("reattached pty sidecar sessions", "count", count)
	}
	return count
}

func (s *Session) detachReattachedDuplicate(ctx context.Context) {
	s.mu.Lock()
	r := s.run
	var backend runBackend
	if r != nil && r.backend != nil {
		r.detaching = true
		r.detached = true
		backend = r.backend
		s.stopBackendTimersLocked()
	}
	s.mu.Unlock()
	if backend != nil {
		dctx, cancel := context.WithTimeout(ctx, time.Second)
		_ = backend.Detach(dctx)
		cancel()
	}
}

func (m *Manager) reattachOne(ctx context.Context, sockPath string) *Session {
	pidPath := strings.TrimSuffix(sockPath, ".sock") + ".pid"
	expectedID := strings.TrimSuffix(filepath.Base(sockPath), ".sock")
	cctx, cancel := context.WithTimeout(ctx, reattachSocketTimeout)
	defer cancel()
	backend, welcome, err := attachSidecar(cctx, sockPath, pidPath, false)
	if err != nil {
		ptyproto.CleanStale(sockPath, pidPath)
		slog.Warn("skipped unreachable pty sidecar", "socket", filepath.Base(sockPath), "error", err)
		return nil
	}
	if welcome.ID == "" || welcome.Generation == "" || welcome.ID != expectedID {
		_ = backend.Detach(cctx)
		return nil
	}
	snapData, snapStart, snapEnd, _, snapErr := backend.Snapshot(cctx, 0, false, 0)
	if snapErr != nil {
		_ = backend.Detach(cctx)
		return nil
	}
	if welcome.Exited {
		backend.markExited(welcome.ExitCode)
	} else if err := backend.startStream(snapEnd); err != nil {
		_ = backend.Detach(cctx)
		return nil
	}

	opts := m.optionsFromWelcome(welcome)
	s := newSession(welcome.ID, welcome.Cwd, welcome.SideChannel.UserTitle, opts)
	s.info.Cmd = append([]string(nil), welcome.Argv...)
	s.info.ConfigID = welcome.ConfigID
	if welcome.CreatedAtUnix > 0 {
		s.info.CreatedAt = time.UnixMilli(welcome.CreatedAtUnix)
	}
	if welcome.LastActiveAtUnix > 0 {
		s.info.LastActiveAt = time.UnixMilli(welcome.LastActiveAtUnix)
	}
	s.info.Cols = welcome.Cols
	s.info.Rows = welcome.Rows
	if s.info.Cols != DefaultCols || s.info.Rows != DefaultRows {
		s.info.Preview = s.preview.Resize(s.info.Cols, s.info.Rows)
	}

	r := newBackendRun(backend, snapStart, snapEnd)
	r.attached = welcome.EverAttached
	s.installRunLocked(r, welcome.Generation)
	if welcome.LastActiveAtUnix > 0 {
		s.info.LastActiveAt = time.UnixMilli(welcome.LastActiveAtUnix)
	}

	// Restore side-channel summary first, then rebuild visible screen from the
	// ring snapshot without side effects (no probes, DA1, bells, or DoneDelay).
	s.applySideChannelLocked(welcome.SideChannel)
	s.rebuildPreviewAndSignalsLocked(snapData, snapStart, welcome.SideChannel.SyncedOffset)
	s.submissions.loadFromCore(welcome.Submissions, time.Now())

	if welcome.Exited {
		code := welcome.ExitCode
		s.info.Status = StatusExited
		s.info.ExitCode = &code
		s.info.Attention = nil
		s.info.ReportedCwd = nil
		s.program = nil
		s.identity = Identity{}
		close(r.readerDone)
		r.markCleanupDone()
		close(r.repliesDone)
		r.endLifetime()
		close(r.done)
		close(s.done)
		return s
	}

	// Preserve original controller across restart with a bounded grace window.
	if s.control != nil && s.controlSub == nil {
		s.startControlGraceLocked()
	}
	s.info.Status = s.outputStatusLocked()
	s.startRun(r)
	return s
}

func (m *Manager) optionsFromWelcome(w ptyproto.WelcomeResp) startOptions {
	policy := AttentionPolicy{
		Mode:          AttentionMode(w.AttentionPolicy.Mode),
		ProgramStatus: w.AttentionPolicy.ProgramStatus,
		AgentProtocol: w.AttentionPolicy.AgentProtocol,
		Notify:        w.AttentionPolicy.Notify,
		Bell:          w.AttentionPolicy.Bell,
		MinTurn:       time.Duration(w.AttentionPolicy.MinTurnMs) * time.Millisecond,
		DoneDelay:     time.Duration(w.AttentionPolicy.DoneDelayMs) * time.Millisecond,
	}
	if policy.Mode == "" {
		policy = AttentionPolicy{
			Mode:          AttentionModeAll,
			ProgramStatus: w.ProgramStatus,
			AgentProtocol: !m.options.DisableAgentProtocol,
			Notify:        true,
			Bell:          !m.options.DisableBellAttention,
		}
	}
	submitDelay := time.Duration(w.SubmitDelayMs) * time.Millisecond
	if submitDelay == 0 && m.options.SubmitDelay != nil && len(w.Argv) > 0 {
		submitDelay = m.options.SubmitDelay(w.Argv)
	}
	return startOptions{
		agentProtocol:   policy.AgentProtocol,
		bellAttention:   policy.Bell,
		programStatus:   policy.ProgramStatus,
		attentionPolicy: policy,
		capacity:        m.options.ScrollbackBytes,
		configID:        w.ConfigID,
		terminalVersion: m.options.TerminalVersion,
		submitDelay:     submitDelay,
		serverEnv:       m.serverEnv(),
		cols:            w.Cols,
		rows:            w.Rows,
	}
}
