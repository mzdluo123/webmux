package hybrid

import (
	"context"
	"errors"
	"fmt"
	"github.com/rainchan/webmux/internal/contract"
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// Answers to an interrupt timeout (D21).
const (
	ChoiceWait   = "wait"
	ChoiceForce  = "force"
	ChoiceCancel = "cancel"
)

const (
	// idlePoll is how often a switch looks at the terminal UI's status
	// while waiting for it to go idle.
	idlePoll = 50 * time.Millisecond
	// keyTimeout bounds writing the interrupt key.
	keyTimeout = 5 * time.Second
)

// SwitchInput asks to move a session to side To, or answers a switch
// waiting in PhaseAwaitingChoice with Choice. AgentSessionID picks one of
// the candidates a SessionAmbiguousError offered when leaving a PTY.
type SwitchInput struct {
	ClientRequestID string
	To              Side
	Choice          string
	AgentSessionID  string
}

// SwitchResult is a finished switch request: the side the session is on.
// Draft (to the terminal only) is the merged text of the prompts that were
// still queued, returned to the requesting device alone; Dropped lists the
// launch arguments the resume command left out; Unsupported the ones the
// chat side cannot apply.
type SwitchResult struct {
	Side        Side
	Draft       string
	Dropped     []string
	Unsupported []string
}

// switchOp is one running switch. done receives its outcome once.
type switchOp struct {
	from, to contract.RuntimeMode
	done     chan switchOutcome
	// choice receives the user's answer while the switch awaits one.
	choice chan string
	// queued is what the queue held when it became the draft, restored if
	// the switch rolls back to the chat.
	queued []QueueItem
	// pick is the user's choice among ambiguous candidates.
	pick string
}

type switchOutcome struct {
	result SwitchResult
	err    error
}

// Switch moves session id to in.To and returns once it got there, rolled
// back, or was cancelled; a retry with the same client request ID gets the
// same outcome. Moving to the chat requires eligibility (an
// *IneligibleError otherwise) and may pause in PhaseAwaitingChoice, which
// another Switch with Choice answers. During a switch every other switch,
// command and close fails with ErrSwitching. A failed switch returns to
// the original side and fails with the reason; a failed rollback leaves
// the session interrupted.
func (s *Service) Switch(ctx context.Context, id string, in SwitchInput) (SwitchResult, error) {
	a, err := s.actor(id)
	if err != nil {
		return SwitchResult{}, err
	}
	if in.Choice != "" {
		switch in.Choice {
		case ChoiceWait, ChoiceForce, ChoiceCancel:
		default:
			return SwitchResult{}, fmt.Errorf("%w: choice 只能是 wait、force 或 cancel", ErrInvalid)
		}
		return once(ctx, &a.recent, in.ClientRequestID, "switch.choice", func(ctx context.Context) (SwitchResult, error) {
			return call(ctx, a, func() (SwitchResult, error) { return a.choose(in.Choice) })
		})
	}
	if in.To != SideTUI && in.To != SideACP {
		return SwitchResult{}, fmt.Errorf("%w: to 只能是 tui 或 acp", ErrInvalid)
	}
	to := targetMode(in.To, a.chatMode)
	if in.AgentSessionID != "" && !to.UsesACP() && a.chatMode.UsesACP() {
		return SwitchResult{}, fmt.Errorf("%w: agentSessionId 只能用于切到聊天", ErrInvalid)
	}
	return once(ctx, &a.recent, in.ClientRequestID, "switch", func(ctx context.Context) (SwitchResult, error) {
		done, err := call(ctx, a, func() (<-chan switchOutcome, error) { return a.beginSwitch(to, in.AgentSessionID) })
		if err != nil {
			return SwitchResult{}, err
		}
		// A switch may wait for the user's choice for as long as it takes:
		// no command timeout applies.
		select {
		case out := <-done:
			return out.result, out.err
		case <-a.quit:
			select {
			case out := <-done:
				return out.result, out.err
			default:
				return SwitchResult{}, errStopped
			}
		}
	})
}

// beginSwitch starts a switch to side to and returns where its outcome
// arrives. Switching to the side the session is on succeeds at once. pick
// chooses among the candidates a SessionAmbiguousError offered.
func (a *actor) beginSwitch(to contract.RuntimeMode, pick string) (<-chan switchOutcome, error) {

	switch {
	case a.state != StateActive || a.isClosing():
		return nil, fmt.Errorf("%w: 会话已结束", ErrConflict)
	case a.switching != nil:
		return nil, ErrSwitching
	case a.starting || a.opening:
		return nil, fmt.Errorf("%w: agent 正在启动或重连，请稍后重试", ErrConflict)
	}
	done := make(chan switchOutcome, 1)
	from := a.mode
	if to == from {
		done <- switchOutcome{result: a.resultOn(to)}
		return done, nil
	}
	op := &switchOp{from: from, to: to, done: done, pick: pick}
	if a.mode.UsesPTY() {
		// Conditions 1-4 now, 5 (session/list, with the connector checked
		// again) in a fresh probe, 6 after it.
		id, ident, known := a.identify()
		t, reason := a.assess(id, ident, known)
		switch reason {
		case "":
		case ReasonConnectorMissing:
			a.setEligibility(reason)
			return nil, &ConnectorMissingError{Connector: a.cmd.Profile.Connector}
		default:
			a.setEligibility(reason)
			return nil, &IneligibleError{Reason: reason}
		}
		a.switching = op
		a.stopProbeTimer()
		a.chat.SwitchError = ""
		a.dirty = true
		a.runProbe(t, func(ans probeAnswer) { a.checked(op, t, ans) })
		return done, nil
	}
	a.switching = op
	a.chat.SwitchError = ""
	a.toTUI(op)
	return done, nil
}

// resultOn is the result of a switch that ended on side.
func (a *actor) resultOn(mode contract.RuntimeMode) SwitchResult {
	r := SwitchResult{Side: viewSide(mode), Dropped: []string{}, Unsupported: []string{}}
	if mode.UsesACP() {
		r.Unsupported = append(r.Unsupported, a.chat.Unsupported...)
	}
	return r
}

// finish ends op with an outcome, published before the requester hears it.
func (a *actor) finish(op *switchOp, result SwitchResult, err error) {
	if a.switching == op {
		a.switching = nil
	}
	a.chat.Phase = ""
	a.dirty = true
	a.flush()
	op.done <- switchOutcome{result: result, err: err}
}

func (a *actor) setPhase(p Phase) {
	a.chat.Phase = p
	a.dirty = true
}

// checked continues a switch to the chat after its probe: the connector
// must be installed, the session listed (5) and not open elsewhere (6),
// else nothing changed. Recently updated sessions standing in for the
// terminal's must come down to one, or the user's pick among them.
func (a *actor) checked(op *switchOp, t target, ans probeAnswer) {
	if key := a.probe.key; key == t && ans.err == nil {
		a.probe.result = probeNotListed
		if ans.listed {
			a.probe.result = probeListed
		}
	}
	reason := ""
	switch {
	case a.state != StateActive || !a.mode.UsesPTY():
		a.finish(op, SwitchResult{}, fmt.Errorf("%w: 会话已结束", ErrConflict))
		return
	case a.shell.Info().Status == session.StatusExited:
		// The terminal UI exited during the check; RunExited was held
		// back by the switch (D23).
		a.interrupt("idle", true)
		a.finish(op, SwitchResult{}, fmt.Errorf("%w: 终端已退出", ErrConflict))
		return
	case errors.Is(ans.err, ErrConnectorMissing):
		a.setConnector(ans.err)
		a.setEligibility(ReasonConnectorMissing)
		a.finish(op, SwitchResult{}, ans.err)
		return
	case ans.err != nil:
		a.finish(op, SwitchResult{}, ans.err)
		return
	case !ans.listed && (t.sid == "" || a.tracksLocks() || a.tracksRegistry()):
		reason = ReasonNoSessionID
	case !ans.listed:
		reason = ReasonNotListed
	case t.sid == "":
		sid, err := pickCandidate(ans.candidates, op.pick)
		if err != nil {
			a.finish(op, SwitchResult{}, err)
			return
		}
		t.sid = sid
	}
	if reason == "" && a.svc.occupied(a.id, t.sid) {
		reason = ReasonOccupied
	}
	if reason == "" && a.externallyHeld(t.sid, true) {
		a.setEligibility(ReasonOccupied)
		a.finish(op, SwitchResult{}, ErrExternalWriter)
		return
	}
	if reason != "" {
		a.setEligibility(reason)
		a.finish(op, SwitchResult{}, &IneligibleError{Reason: reason})
		return
	}
	if op.to.UsesPTY() {
		// A /new or /resume during the probe invalidates the checked SID.
		id, ident, known := a.identify()
		current, reason := a.assess(id, ident, known)
		if reason == "" && (current.cwd != t.cwd || current.sid != "" && current.sid != t.sid) {
			reason = ReasonNotListed
		}
		if reason != "" {
			a.finish(op, SwitchResult{}, &IneligibleError{Reason: reason})
			return
		}
		if a.agentSessionID != t.sid {
			a.agentSessionChanged(t.sid, id.Title, id.TitleSeq)
		}
	}
	a.adoptProbeTitle(t.sid, ans)
	busy := a.tuiTurnBusy(a.shell.Info())
	a.mode = ""
	a.setPhase(PhaseStopping)
	if busy {
		a.setPhase(PhaseInterrupting)
	}
	a.flush()
	// Terminal clients leave now; they may attach again if the user
	// cancels.
	a.shell.MoveClients()
	a.svc.log.Info("hybrid switch started", "id", a.id, "to", string(op.to), "interrupt", busy)
	a.subtask(func() { a.runFromTUI(op, t, busy) })
}

// pickCandidate is the one candidate, else the user's pick among them, else
// a SessionAmbiguousError offering them.
func pickCandidate(candidates []Candidate, pick string) (string, error) {
	if len(candidates) == 1 {
		return candidates[0].AgentSessionID, nil
	}
	if pick != "" && slices.ContainsFunc(candidates, func(c Candidate) bool { return c.AgentSessionID == pick }) {
		return pick, nil
	}
	return "", &SessionAmbiguousError{Candidates: candidates}
}

// runFromTUI releases the old writer before starting either ACP or a fresh
// PTY. Both directions of an enhanced switch use the same interrupt policy.
func (a *actor) runFromTUI(op *switchOp, t target, busy bool) {
	if busy {
		switch a.interruptTUI(op) {
		case interruptCancelled:
			a.sync(func() { a.switchCancelled(op) })
			return
		case interruptGone:
			return
		}
	}
	if op.to.UsesPTY() {
		// No new background probes start while switching.
		a.probes.Wait()
		if a.svc.occupied(a.id, t.sid) {
			a.sync(func() {
				a.mode = op.from
				a.finish(op, SwitchResult{}, &IneligibleError{Reason: ReasonOccupied})
			})
			return
		}
	}
	var pid int
	if !a.sync(func() { a.setPhase(PhaseStopping); pid = a.shell.Identity().PID }) {
		return
	}
	ctx, cancel := context.WithTimeout(a.lifetime(), a.closeWait())
	err := a.shell.EndRun(ctx)
	cancel()
	if err != nil && !errors.Is(err, session.ErrNoRun) {
		if a.lifetime().Err() != nil {
			return
		}
		a.svc.log.Warn("hybrid terminal did not stop for a switch", "id", a.id, "error", err)
		a.sync(func() {
			a.switchAbandoned(op, failure{err: fmt.Errorf("%w: 终端未能结束", ErrConflict), public: "终端未能结束"})
		})
		return
	}
	var epoch int
	if !a.sync(func() { a.setPhase(PhaseStarting); a.epoch++; epoch = a.epoch; a.processGone(pid) }) {
		return
	}
	if op.to.UsesPTY() {
		a.resumeTUIForSwitch(op, t.sid, "")
		return
	}
	res := a.openACP(epoch, t.sid, t.cwd, false, func() bool {
		return a.sync(func() { a.setPhase(PhaseLoading); a.restartLog() })
	})
	if res.fail != nil {
		a.rollbackToTUI(op, t.sid, *res.fail)
		return
	}
	if !a.sync(func() { a.switchedToACP(op, t, res) }) {
		_ = res.link.stop()
	}
}

// switchCancelled keeps the terminal side after the user cancelled; a
// terminal UI that exited meanwhile interrupts the session (D23).
func (a *actor) switchCancelled(op *switchOp) {
	a.mode = op.from
	if a.agentSessionID == "" && a.titleSession != "" {
		a.title, a.titleSession = "", ""
	}
	a.svc.log.Info("hybrid switch cancelled", "id", a.id)
	if a.shell.Info().Status == session.StatusExited {
		a.interrupt("idle", true)
	}
	a.finish(op, a.resultOn(op.from), nil)
}

func (a *actor) switchedToACP(op *switchOp, t target, res openResult) {
	a.mode = op.to
	a.agentCwd = t.cwd
	a.installLink(res.link, res.init, res.config, res.notes)
	a.emit(Event{Kind: EventMarker, Marker: &Marker{Kind: MarkerSwitched, Side: SideACP}})
	pid := res.link.sidecar.PID()
	process := processIdentity(pid)
	a.record(true, func(r *Record) {
		r.setMode(op.to)
		r.PID, r.Process = pid, process
		r.SetAgentSessionID(t.sid)
	})
	a.stopProbeTimer()
	a.probe = probeState{running: a.probe.running}
	a.reconnects = 0
	a.svc.log.Info("hybrid switch finished", "id", a.id, "side", string(SideACP))
	a.finish(op, a.resultOn(op.to), nil)
	a.checkLink()
}
