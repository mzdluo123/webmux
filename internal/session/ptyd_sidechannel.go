//go:build linux || darwin

package session

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/attentionkind"
	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
)

func signalLayerName(l signalLayer) string {
	switch l {
	case layerBell:
		return "bell"
	case layerNotify:
		return "notify"
	case layerAgent:
		return "agent"
	case layerProgram:
		return "program"
	default:
		return ""
	}
}

func parseSignalLayer(name string, src AttentionSource) signalLayer {
	switch name {
	case "bell":
		return layerBell
	case "notify":
		return layerNotify
	case "agent":
		return layerAgent
	case "program":
		return layerProgram
	}
	if src == SourceAgent || src == SourceCLI {
		return layerAgent
	}
	return layerNotify
}

func (s *Session) applySideChannelLocked(sc ptyproto.SideChannelState) {
	if sc.UserTitle != "" {
		s.userTitle = sc.UserTitle
		s.info.Title = sc.UserTitle
		s.info.PlaceholderTitle = false
	} else if sc.OSCTitle != "" {
		if title := AutomaticTitle(sc.OSCTitle); title != "" {
			s.info.Title = title
			s.info.PlaceholderTitle = false
		}
	}
	if len(sc.Labels) > 0 {
		s.info.Labels = maps.Clone(sc.Labels)
	}
	s.info.ParentID = sc.ParentID
	s.info.Unread = sc.Unread
	s.structured = sc.Structured
	if sc.Controller != nil && sc.Controller.ClientID != "" && !strings.HasPrefix(sc.Controller.ClientID, serverClientPrefix) {
		s.control = &Controller{
			ClientID: sc.Controller.ClientID,
			Label:    sc.Controller.Label,
			Since:    time.UnixMilli(sc.Controller.SinceUnix),
		}
	}
	if sc.ReportedCwd != nil && sc.ReportedCwd.Path != "" {
		s.info.ReportedCwd = &ReportedCwd{
			Path:   sc.ReportedCwd.Path,
			Host:   sc.ReportedCwd.Host,
			Remote: sc.ReportedCwd.Remote,
			Since:  time.UnixMilli(sc.ReportedCwd.SinceUnix),
		}
	}
	if sc.Attention != nil && sc.Attention.Kind != "" {
		src := AttentionSource(sc.Attention.Source)
		s.info.Attention = &Attention{
			Kind:    attentionkind.Kind(sc.Attention.Kind),
			Source:  src,
			Since:   time.UnixMilli(sc.Attention.SinceUnix),
			Message: sc.Attention.Message,
			layer:   parseSignalLayer(sc.Attention.Layer, src),
		}
	}
	if sc.Program != nil && sc.Program.State != "" {
		s.program = &programRecord{state: sc.Program.State, kind: sc.Program.Kind}
	}
	s.identity = Identity{
		Title:          sc.Identity.Title,
		TitleSeq:       sc.Identity.TitleSeq,
		WarpSessionID:  sc.Identity.WarpSessionID,
		WarpAgent:      sc.Identity.WarpApp,
		WarpCwd:        sc.Identity.WarpCwd,
		ProgramApp:     sc.Identity.ProgramApp,
		ProgramChildID: sc.Identity.ProgramChildID,
	}
	// Restore persistent DEC modes before feeding the retained ring buffer so
	// modes set before a 2 MiB wrap survive unless turned off in recent bytes.
	if sc.ColorSchemeReports {
		s.preview.Feed([]byte("\x1b[?2031h"))
	}
	if sc.BracketedPaste {
		s.preview.Feed([]byte("\x1b[?2004h"))
	}
}

func (s *Session) rebuildPreviewAndSignalsLocked(snap []byte, snapStart, syncedOffset uint64) {
	if len(snap) == 0 {
		return
	}
	s.info.Preview = s.preview.Feed(snap)
	hostname, _ := os.Hostname()
	// Side-effect-free signal handler: restores Title, Cwd, Identity and root
	// ProgramStatus (including attention transitions) without firing Probe,
	// primaryAttrs, Bell, Notify or DoneDelay timers.
	ro := &SignalHandler{
		Title: func(title string) {
			title = AutomaticTitle(title)
			s.identity.Title = title
			s.identity.TitleSeq++
			if s.userTitle == "" {
				if title != "" {
					s.info.Title = title
					s.info.PlaceholderTitle = false
				} else {
					s.info.Title = filepath.Base(s.info.Cwd)
					s.info.PlaceholderTitle = true
				}
			}
		},
		Cwd: func(path, host string) {
			remote := !reportedHostIsLocal(host, hostname)
			s.info.ReportedCwd = &ReportedCwd{Path: path, Host: host, Remote: remote, Since: s.info.LastActiveAt}
		},
		Identity: func(id Identity) {
			s.identity.mergeSignals(id)
		},
		ProgramStatus: func(state, kind string) {
			if !s.programStatus {
				return
			}
			s.structured = true
			if state == "clear" {
				if s.program != nil {
					s.program = nil
					s.info.Attention = nil
				}
				return
			}
			s.program = &programRecord{state: state, kind: kind}
			switch state {
			case "blocked":
				k := attentionkind.Question
				if kind == "permission" {
					k = attentionkind.Permission
				}
				if s.allowsAttentionKindLocked(k) {
					s.info.Attention = &Attention{Kind: k, Source: SourceAgent, Since: s.info.LastActiveAt, layer: layerProgram}
					s.info.Unread = true
				}
			case "done":
				if s.allowsAttentionKindLocked(attentionkind.Done) {
					s.info.Attention = &Attention{Kind: attentionkind.Done, Source: SourceAgent, Since: s.info.LastActiveAt, layer: layerProgram}
					s.info.Unread = true
				}
			case "error":
				if s.allowsAttentionKindLocked(attentionkind.Error) {
					s.info.Attention = &Attention{Kind: attentionkind.Error, Source: SourceAgent, Since: s.info.LastActiveAt, layer: layerProgram}
					s.info.Unread = true
				}
			case "working", "idle":
				s.info.Attention = nil
			}
		},
		Prompt: func() {
			if s.program != nil && (s.program.state == "working" || s.program.state == "blocked") {
				s.dropProgramLocked()
			}
		},
		Reset: func() {
			s.dropProgramLocked()
		},
	}
	// If syncedOffset falls inside snap, replay only bytes strictly after
	// syncedOffset for signal catch-up; otherwise replay full snap read-only.
	catchup := snap
	if syncedOffset > snapStart {
		delta := syncedOffset - snapStart
		if delta >= uint64(len(snap)) {
			catchup = nil
		} else {
			catchup = snap[delta:]
		}
	}
	if len(catchup) > 0 {
		s.osc.Feed(catchup, ro)
	}
}

func (s *Session) sideChannelSnapshotLocked() ptyproto.SideChannelState {
	_, end := s.run.ringRange()
	sc := ptyproto.SideChannelState{
		SyncedOffset:       end,
		UserTitle:          s.userTitle,
		OSCTitle:           s.identity.Title,
		Labels:             maps.Clone(s.info.Labels),
		ParentID:           s.info.ParentID,
		Unread:             s.info.Unread,
		Structured:         s.structured,
		ColorSchemeReports: s.preview.ColorSchemeReports(),
		BracketedPaste:     s.preview.BracketedPaste(),
		Identity: ptyproto.IdentitySnapshot{
			Title:          s.identity.Title,
			TitleSeq:       s.identity.TitleSeq,
			WarpSessionID:  s.identity.WarpSessionID,
			WarpApp:        s.identity.WarpAgent,
			WarpCwd:        s.identity.WarpCwd,
			ProgramApp:     s.identity.ProgramApp,
			ProgramChildID: s.identity.ProgramChildID,
		},
	}
	if s.control != nil && !strings.HasPrefix(s.control.ClientID, serverClientPrefix) {
		sc.Controller = &ptyproto.ControllerInfo{
			ClientID:  s.control.ClientID,
			Label:     s.control.Label,
			SinceUnix: s.control.Since.UnixMilli(),
		}
	}
	if s.info.ReportedCwd != nil {
		sc.ReportedCwd = &ptyproto.ReportedCwdSnapshot{
			Path:      s.info.ReportedCwd.Path,
			Host:      s.info.ReportedCwd.Host,
			Remote:    s.info.ReportedCwd.Remote,
			SinceUnix: s.info.ReportedCwd.Since.UnixMilli(),
		}
	}
	if s.info.Attention != nil {
		sc.Attention = &ptyproto.AttentionSnapshot{
			Kind:      string(s.info.Attention.Kind),
			Layer:     signalLayerName(s.info.Attention.layer),
			Source:    string(s.info.Attention.Source),
			SinceUnix: s.info.Attention.Since.UnixMilli(),
			Message:   s.info.Attention.Message,
		}
	}
	if s.program != nil {
		sc.Program = &ptyproto.ProgramSnapshot{State: s.program.state, Kind: s.program.kind}
	}
	return sc
}

func (s *Session) finalSidePatchLocked() any {
	sc := s.sideChannelSnapshotLocked()
	var ever *bool
	if s.run != nil && s.run.attached {
		v := true
		ever = &v
	}
	return ptyproto.MetaPatch{EverAttached: ever, SideChannel: &sc}
}

func (s *Session) scheduleSideSyncLocked(everAttached bool) {
	if s.run == nil || s.run.backend == nil || s.run.detaching {
		return
	}
	if everAttached {
		v := true
		backend := s.run.backend
		sc := s.sideChannelSnapshotLocked()
		go backend.SyncMeta(ptyproto.MetaPatch{EverAttached: &v, SideChannel: &sc})
		return
	}
	if s.sideSyncTimer != nil {
		return
	}
	s.sideSyncTimer = time.AfterFunc(150*time.Millisecond, func() {
		s.mu.Lock()
		s.sideSyncTimer = nil
		if s.run == nil || s.run.backend == nil || s.run.detaching {
			s.mu.Unlock()
			return
		}
		backend := s.run.backend
		patch := s.finalSidePatchLocked()
		s.mu.Unlock()
		backend.SyncMeta(patch)
	})
}

func (s *Session) startControlGraceLocked() {
	s.startControlGraceForLocked(controlGracePeriod)
}

func (s *Session) startControlGraceForLocked(d time.Duration) {
	if s.controlGraceTimer != nil {
		s.controlGraceTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(d, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.controlGraceTimer != timer {
			return
		}
		s.controlGraceTimer = nil
		if s.control != nil && s.controlSub == nil {
			s.control = nil
			s.broadcastLocked(s.controlLocked())
			s.scheduleSideSyncLocked(false)
		}
	})
	s.controlGraceTimer = timer
}

func (s *Session) cancelControlGraceLocked() {
	if s.controlGraceTimer != nil {
		s.controlGraceTimer.Stop()
		s.controlGraceTimer = nil
	}
}

func (l *submissionLog) loadFromCore(entries []ptycore.SubmissionEntry, now time.Time) {
	if len(entries) == 0 {
		return
	}
	if l.records == nil {
		l.records = make(map[string]*submissionRecord, len(entries))
	}
	for _, e := range entries {
		if e.Status.ID == "" {
			continue
		}
		at := time.UnixMilli(e.AtUnix)
		if now.Sub(at) >= submissionRetention {
			continue
		}
		if _, exists := l.records[e.Status.ID]; exists {
			continue
		}
		l.records[e.Status.ID] = &submissionRecord{
			status: SubmissionStatus{
				ID:    e.Status.ID,
				State: SubmissionState(e.Status.State),
				Error: e.Status.Error,
			},
			client: e.Client,
			at:     at,
		}
		l.order = append(l.order, e.Status.ID)
	}
}
