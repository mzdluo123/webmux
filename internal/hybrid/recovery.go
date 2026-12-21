package hybrid

import (
	"context"
	"errors"
	"fmt"
	"github.com/rainchan/webmux/internal/acp"
	"github.com/rainchan/webmux/internal/runtime"
	"github.com/rainchan/webmux/internal/session"
	"slices"
	"time"
)

// maxCandidates bounds the agent sessions a SessionMissingError offers.
const maxCandidates = 20

// Candidate is an agent session offered when a record's agent session can
// no longer be found: another session its agent lists in the same
// directory.
type Candidate struct {
	AgentSessionID string
	Title          string
	UpdatedAt      time.Time
}

// SessionMissingError refuses a resume whose agent session is no longer
// listed in the recorded directory. Candidates are the directory's
// sessions, most recently updated first.
type SessionMissingError struct {
	Candidates []Candidate
}

func (e *SessionMissingError) Error() string { return ErrSessionMissing.Error() }

func (e *SessionMissingError) Unwrap() error { return ErrSessionMissing }

// SessionAmbiguousError refuses a switch or an unresolved resume when
// several agent sessions were updated since the terminal run started and
// nothing tells which one it has open. Candidates are those sessions, most
// recently updated first; the operation can be asked again with one of them.
type SessionAmbiguousError struct {
	Candidates []Candidate
}

func (e *SessionAmbiguousError) Error() string { return ErrSessionAmbiguous.Error() }

func (e *SessionAmbiguousError) Unwrap() error { return ErrSessionAmbiguous }

// ResumeInput resumes a closed or interrupted session on Side (empty: the
// recorded side). AgentSessionID selects a candidate a SessionMissingError
// or SessionAmbiguousError offered. Env is the launch config's current
// environment, nil once the config was deleted; like at creation it only
// reaches the processes.
type ResumeInput struct {
	ClientRequestID string
	Side            Side
	AgentSessionID  string
	Env             map[string]string
	Attention       *session.AttentionPolicy
	// Prepare binds cached feature state before the resumed shell's created
	// event is visible, returning an optional rollback invoked if resume fails.
	Prepare func(*session.Session) func()
}

// Resume brings closed or interrupted session id back under its ID on
// in.Side (default: the recorded side) and returns its shell once that side
// runs. The agent session (the recorded one, or in.AgentSessionID) must
// still be listed in the recorded directory, else a *SessionMissingError
// offers the others, and open in no other session. A terminal-side record
// from before its candidate ID was stored resolves the sessions created by
// that run first. Then the terminal UI resumes it, or a new ACP process
// loads it and gets the recorded option values back (D25); without an agent
// session the side starts a new conversation. The command is the record's
// snapshot; the record becomes active and a queue the interruption lost shows
// as ChatState.QueueLost.
// A failed resume leaves the record as it was. A retry with the same client
// request ID gets the first outcome.
func (s *Service) Resume(ctx context.Context, id string, in ResumeInput) (*session.Session, error) {
	if err := s.beginOperation(); err != nil {
		return nil, err
	}
	defer s.starting.Done()
	if in.Side != "" && in.Side != SideTUI && in.Side != SideACP {
		return nil, fmt.Errorf("%w: side 只能是 tui 或 acp", ErrInvalid)
	}
	if err := s.Unavailable(); err != nil {
		return nil, err
	}
	return once(ctx, &s.resumes, in.ClientRequestID, "resume "+id, func(context.Context) (*session.Session, error) {
		return s.resume(id, in)
	})
}

func (s *Service) resume(id string, in ResumeInput) (*session.Session, error) {
	release, err := s.claim(id)
	if err != nil {
		return nil, err
	}
	defer release()
	rec, err := s.Recoverable(id)
	if err != nil {
		return nil, err
	}
	side := in.Side
	if side == "" {
		side = rec.Side
	}
	if rec.TernChat {
		if in.Side != "" {
			rec.TernActive = in.Side == SideACP
		}
		side = SideTUI
	}

	if rec.Released != nil {
		return nil, fmt.Errorf("%w: 工作树已释放空间，请先重建工作树再恢复", ErrConflict)
	}
	cmd, err := s.agents.Parse(rec.Cmd)
	if err != nil {
		return nil, fmt.Errorf("%w: 记录中的命令不能用于混合会话: %w", ErrInvalid, err)
	}
	if rec.TernChat && (!cmd.Profile.TernChat || cmd.Profile.Name != rec.Agent) {
		return nil, fmt.Errorf("%w: 记录中的命令不支持增强聊天", ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	err = s.clear(ctx, id)
	cancel()
	if err != nil {
		return nil, err
	}
	sid := rec.AgentSessionID
	if in.AgentSessionID != "" {
		sid = in.AgentSessionID
	}
	a := newActor(s, cmd, rec.Cwd, rec.ConfigID, side, in.Attention)
	a.ternChat, a.ternActive = rec.TernChat, rec.TernActive
	resumed := false
	var rollback func()
	defer func() {
		if !resumed {
			s.clearMetadata(a.id)
			if rollback != nil {
				rollback()
			}
		}
	}()
	a.agentSessionID = sid
	a.title, a.titleSession = rec.Title, sid
	a.recordTitle = rec.Title
	// recordWorkspace starts nil: the fresh shell has not reported an
	// association yet, so its unset workspace must not clear the saved one.
	a.chat.QueueLost = rec.QueuedCount
	if rec.PermissionMode == PermissionAsk {
		a.chat.PermissionMode = PermissionAsk
	}
	shell, err := s.manager.CreateShell(session.ShellInput{
		CreateInput: session.CreateInput{
			Cwd: rec.Cwd, Cmd: cmd.TUIArgv(), Name: rec.Name, Env: in.Env, ConfigID: rec.ConfigID,
			Attention: in.Attention,
		},
		ID:      id,
		Overlay: a.overlay(),
		Prepare: func(shell *session.Session) {
			a.id, a.shell = id, shell
			a.publishMetadata()
			if in.Prepare != nil {
				rollback = in.Prepare(shell)
			}
		},
	}, a)
	if err != nil {
		return nil, shellError(err)
	}
	a.id, a.shell = id, shell

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = s.manager.Remove(id)
		return nil, fmt.Errorf("%w: 服务已关闭", ErrUnavailable)
	}
	s.actors[id] = a
	s.mu.Unlock()
	go a.run()
	go a.watchShell()
	go a.observeLoop()
	applied := false
	started := make(chan error, 1)
	root := s.runtimeRoot(rec.Agent, rec.Cwd, in.Env)
	var candidatesSince time.Time
	if rec.Side == SideTUI && sid == "" {
		candidatesSince = rec.CreatedAt
	}
	a.post(func() { a.resume(started, sid, root, candidatesSince, &applied) })
	if err := awaitStarted(a, started); err != nil {
		if errors.Is(err, errStopped) {
			<-a.quit
			a.probes.Wait()
			a.subtasks.Wait()
			if !applied {
				_ = s.manager.Remove(id)
			}
		}
		return nil, err
	}
	resumed = true
	return shell, nil
}

// resumeResult is a finished resume start.
type resumeResult struct {
	agentSessionID string
	link           *acpLink
	init           acp.InitializeResponse
	config         []acp.ConfigOption
	historyRoot    string
	notes          []string
	// loaded: the ACP process loaded the existing agent session.
	loaded  bool
	resumed bool
	pid     int
	process *runtime.Identity
	// err is user-facing and may carry the agent's stderr: never log it.
	err error
}

// resume starts the resumed session's side on agent session sid in a
// subtask and reports the outcome on started once the actor applied it.
// When the actor ended first, the subtask stops the ACP process or terminal
// run it started and reports errStopped.
func (a *actor) resume(started chan<- error, sid, root string, candidatesSince time.Time, applied *bool) {
	a.starting = true
	a.epoch++
	epoch, side := a.epoch, a.side
	a.subtask(func() {
		res := a.resumeSide(epoch, side, sid, candidatesSince)
		res.historyRoot = root
		if !a.sync(func() {
			if applied != nil {
				*applied = true
			}
			a.resumed(started, res)
		}) {
			if res.link != nil {
				_ = res.link.stop()
			} else if res.err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), a.closeWait())
				_ = a.shell.EndRun(ctx)
				cancel()
			}
			started <- errStopped
		}
	})
}

// resumeSide verifies agent session sid, when there is one, and starts
// side on it: the terminal UI's resume command, or an ACP process that
// loads it. A terminal-side record without an ID first resolves the candidate
// sessions created since candidatesSince. The terminal side does not need the
// profile's connector: a missing one only skips the session-list checks. It
// runs in a subtask; a failure leaves no process running.
func (a *actor) resumeSide(epoch int, side Side, sid string, candidatesSince time.Time) resumeResult {
	if a.lifetime().Err() != nil {
		return resumeResult{err: errStopped}
	}
	resolved := false
	if sid == "" && !candidatesSince.IsZero() && a.identityFallback() {
		ans := a.listed(a.probeCtx, target{cwd: a.cwd}, candidatesSince)
		if side == SideTUI && errors.Is(ans.err, ErrConnectorMissing) {
			ans.err = nil
		}
		if ans.err != nil {
			return resumeResult{err: ans.err}
		}
		if ans.listed {
			var err error
			sid, err = pickCandidate(ans.candidates, "")
			if err != nil {
				return resumeResult{err: err}
			}
			resolved = true
		}
	}
	if sid != "" && resolved {
		if a.externalWriterNow(sid) {
			return resumeResult{err: ErrExternalWriter}
		}
		if a.svc.occupied(a.id, sid) {
			return resumeResult{err: fmt.Errorf("%w: %s", ErrConflict, reasonText(ReasonOccupied))}
		}
	}
	if sid != "" && !resolved && side == SideACP {
		r := a.verifyAndOpenACP(epoch, sid, a.cwd)
		if r.fail != nil {
			return resumeResult{err: r.fail.err}
		}
		pid := r.link.sidecar.PID()
		return resumeResult{agentSessionID: sid, link: r.link, init: r.init, config: r.config, notes: r.notes, loaded: !r.resumed, resumed: r.resumed, pid: pid, process: processIdentity(pid)}
	}
	if sid != "" && !resolved {
		err := a.verify(sid)
		if side == SideTUI && errors.Is(err, ErrConnectorMissing) {
			err = nil
			if a.svc.occupied(a.id, sid) {
				err = fmt.Errorf("%w: %s", ErrConflict, reasonText(ReasonOccupied))
			}
		}
		if err != nil {
			return resumeResult{err: err}
		}
	}
	if side == SideTUI {
		if a.lifetime().Err() != nil {
			return resumeResult{err: errStopped}
		}
		argv := a.cmd.TUIArgv()
		if sid != "" {
			if err := a.prepareTUIResume(sid); err != nil {
				a.svc.log.Warn("hybrid terminal resume preparation failed", "id", a.id, "error", err)
				return resumeResult{err: fmt.Errorf("%w: 准备终端会话失败", ErrAgent)}
			}
			argv, _ = a.cmd.ResumeArgv(sid)
		}
		if a.lifetime().Err() != nil {
			return resumeResult{err: errStopped}
		}
		if err := a.startTUI(argv, a.ternActive); err != nil {
			return resumeResult{err: fmt.Errorf("%w: 启动终端失败: %w", ErrInvalid, err)}
		}
		pid := a.shell.Identity().PID
		return resumeResult{agentSessionID: sid, pid: pid, process: processIdentity(pid)}
	}
	if sid == "" {
		r := a.spawnACP(epoch)
		return resumeResult{link: r.link, init: r.init, config: r.config, notes: r.notes, pid: r.pid, process: r.process, err: r.err}
	}
	r := a.openACP(epoch, sid, a.cwd, false, nil)
	if r.fail != nil {
		return resumeResult{err: r.fail.err}
	}
	pid := r.link.sidecar.PID()
	return resumeResult{agentSessionID: sid, link: r.link, init: r.init, config: r.config, notes: r.notes, loaded: !r.resumed, resumed: r.resumed, pid: pid, process: processIdentity(pid)}
}

// verifyAndOpenACP connects one ACP process, checks local occupancy and
// external-writer guards, and optimistically loads sid on that connection.
// Only when session/load fails does it fall back to session/list on the same
// connection to report a *SessionMissingError with candidates, avoiding the
// full directory scan on every normal resume.
func (a *actor) verifyAndOpenACP(epoch int, sid, cwd string) openResult {
	if a.externalWriterNow(sid) {
		return openResult{fail: &failure{err: ErrExternalWriter, public: ErrExternalWriter.Error()}}
	}
	if a.svc.occupied(a.id, sid) {
		occ := fmt.Errorf("%w: %s", ErrConflict, reasonText(ReasonOccupied))
		return openResult{fail: &failure{err: occ, public: occ.Error()}}
	}
	link, init, fail := a.connect(epoch)
	if fail != nil {
		return openResult{fail: fail}
	}
	if a.svc.occupied(a.id, sid) {
		_ = link.stop()
		occ := fmt.Errorf("%w: %s", ErrConflict, reasonText(ReasonOccupied))
		return openResult{fail: &failure{err: occ, public: occ.Error()}}
	}
	if a.externalWriterNow(sid) {
		_ = link.stop()
		return openResult{fail: &failure{err: ErrExternalWriter, public: ErrExternalWriter.Error()}}
	}
	return a.openOnLinkOrMissing(link, init, sid, cwd)
}

// verify checks before a resume that agent session sid is still listed in
// the recorded directory (a *SessionMissingError offering the others when
// not) and open in no other session.
func (a *actor) verify(sid string) error {
	if a.externalWriterNow(sid) {
		return ErrExternalWriter
	}
	if a.svc.occupied(a.id, sid) {
		return fmt.Errorf("%w: %s", ErrConflict, reasonText(ReasonOccupied))
	}
	listed, err := a.sessions(a.probeCtx, a.cwd, sid)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(listed, func(s acp.SessionInfo) bool { return s.SessionID == sid }) {
		return &SessionMissingError{Candidates: candidates(listed)}
	}
	if a.svc.occupied(a.id, sid) {
		return fmt.Errorf("%w: %s", ErrConflict, reasonText(ReasonOccupied))
	}
	return nil
}

// candidates orders listed sessions most recently updated first, at most
// maxCandidates. An update time the agent did not report sorts last.
func candidates(listed []acp.SessionInfo) []Candidate {
	out := make([]Candidate, 0, len(listed))
	for _, s := range listed {
		at, _ := time.Parse(time.RFC3339Nano, s.UpdatedAt)
		out = append(out, Candidate{AgentSessionID: s.SessionID, Title: s.Title, UpdatedAt: at.UTC()})
	}
	slices.SortStableFunc(out, func(a, b Candidate) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return out[:min(len(out), maxCandidates)]
}

// resumed applies a finished resume: the session is active again on its
// side and its record says so, or the shell is dropped and the record
// kept as it was. A terminal UI that already exited left the session
// interrupted (D23).
func (a *actor) resumed(started chan<- error, res resumeResult) {
	a.starting = false
	if res.err != nil {
		a.end()
		if err := a.svc.manager.Remove(a.id); err != nil {
			a.svc.log.Warn("hybrid shell removal failed", "id", a.id, "error", err)
		}
		started <- res.err
		return
	}
	a.dirty = true
	a.nativeContinue = res.resumed
	if res.agentSessionID != "" {
		a.agentSessionID = res.agentSessionID
		if a.titleSession == "" {
			a.titleSession = res.agentSessionID
		}
	}
	if res.link != nil {
		a.installLink(res.link, res.init, res.config, res.notes)
		if res.loaded {
			a.emit(Event{Kind: EventMarker, Marker: &Marker{Kind: MarkerLoaded, Side: SideACP}})
		}
	}
	side, sid, active, pid, process := a.side, a.agentSessionID, a.state == StateActive, res.pid, res.process
	if side == SideTUI {
		// resumeSide starts the resume command when there is an ID.
		a.resumedSID = sid
		a.runStart = time.Now()
	}
	a.record(true, func(r *Record) {
		r.Side = side
		r.TernActive = a.ternActive
		r.SetAgentSessionID(sid)
		r.HistoryRoot = res.historyRoot
		if active {
			r.ResumeOnOpen = false
			r.State, r.Activity, r.InterruptedAt, r.QueuedCount = StateActive, "", nil, 0
			r.PID, r.Process = pid, process
		}
	})
	a.svc.log.Info("hybrid session resumed", "id", a.id, "side", string(side), "agent", a.cmd.Profile.Name)
	// The caller answers with the shell's info: publish the side first.
	a.flush()
	started <- nil
	a.checkLink()
	a.afterTransition()
}

// MarkReleased records that the worktree of closed or interrupted records
// ids was released as rel, writing the file at once so a restart sees the
// mark before the directory is deleted.
func (s *Service) MarkReleased(_ context.Context, ids []string, rel Release) error {
	if err := s.records.markReleased(ids, rel); err != nil {
		return err
	}
	s.log.Info("hybrid records released", "release", rel.ID, "records", len(ids))
	return nil
}

// ClearReleased removes release releaseID from every record carrying it
// and returns their IDs; none is not an error.
func (s *Service) ClearReleased(_ context.Context, releaseID string) ([]string, error) {
	return s.records.clearReleased(releaseID)
}

// AgentLabel is the display title and icon of agent name, empty for an
// agent this build does not know.
func (s *Service) AgentLabel(name string) (title, icon string) {
	if a, ok := s.agents.Lookup(name); ok {
		p := a.Profile()
		return p.Title, p.Icon
	}
	return "", ""
}
