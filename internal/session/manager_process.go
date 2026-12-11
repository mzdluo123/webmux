package session

import (
	"os"

	"github.com/rainchan/webmux/internal/procpeek"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

// ContainsProcess reports whether pid runs inside a WebMux session: on Linux
// it or an ancestor carries a WEBMUX_SESSION_ID marker, or one of its ancestors
// is a session leader, a member of a session's terminal session, a Sidecar
// ptyd process, or this server itself (the Linux subreaper adopts orphaned
// session descendants). macOS cannot read other processes' environments, so
// only the process tree counts there.
func (m *Manager) ContainsProcess(pid int) bool {
	_, inside := m.ProcessSession(pid)
	return inside
}

// ProcessSession reports which session pid runs in. id is empty when pid is
// inside some session but its session cannot be named, such as an orphan the
// server adopted, or when the marked session no longer exists.
func (m *Manager) ProcessSession(pid int) (id string, inside bool) {
	table := procpeek.Processes()
	leaders := make(map[int]string)
	knownIDs := make(map[string]bool)
	if m.options.StateDir != "" {
		if ptyDir, err := runtime.PTYDir(m.options.StateDir, os.Getenv); err == nil {
			for spid, sid := range ptyproto.LiveSidecarPIDs(ptyDir) {
				leaders[spid] = sid
				knownIDs[sid] = true
			}
		}
	}
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
		knownIDs[s.info.ID] = true
	}
	m.mu.Unlock()
	if marker, blocked := procpeek.CheckPeerSessionMarker(table, pid, func(sid string) bool {
		return knownIDs[sid]
	}); blocked {
		if marker != "" {
			if _, err := m.Get(marker); err == nil {
				return marker, true
			}
		}
		return "", true
	}
	for _, s := range sessions {
		s.mu.Lock()
		if s.info.Status == StatusRunning {
			if childPID := s.run.pid(); childPID > 0 {
				leaders[childPID] = s.info.ID
			}
		}
		if s.run != nil && s.run.backend != nil {
			if hostPID := s.run.backend.HostPID(); hostPID > 0 {
				leaders[hostPID] = s.info.ID
			}
		}
		for sidecar := range s.sidecars {
			leaders[sidecar.pid] = s.info.ID
		}
		s.mu.Unlock()
	}
	return procpeek.TreeOwner(table, pid, os.Getpid(), leaders)
}
