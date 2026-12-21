package hybrid

import (
	"errors"
	"github.com/rainchan/webmux/internal/contract"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/acp"
	"github.com/rainchan/webmux/internal/agent/omp"
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/session"
)

// An omitted recovery view must not apply enhanced chat's new-session default.
func TestTernResumeRetainsTerminalInput(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI)
	in.TernChat = true
	s := h.create(in)
	id := s.Info().ID
	tuiTurn(t, s, "before")
	h.waitEligible(id)
	sid := h.record(id).AgentSessionID
	h.closeSession(id)

	resumed := h.mustResume(id, ResumeInput{Env: in.Env})
	h.waitEligible(id)
	if rec := h.record(id); rec.AgentSessionID != sid || !rec.TernChat || rec.TernActive {
		t.Fatalf("lost terminal selection or identity: %+v", rec)
	}
	if _, err := h.svc.Settings(ctxT(t), id); !errors.Is(err, ErrWrongSide) {
		t.Fatalf("ANSI view acquired ACP settings: %v", err)
	}
	result, err := h.svc.Input(ctxT(t), id, session.InputRequest{ClientRequestID: rid(), Text: "after", Submit: true})
	if err != nil || result.Side != string(SideTUI) {
		t.Fatalf("terminal input: %+v, %v", result, err)
	}
	waitFor(t, "resumed terminal reply", func() bool {
		return strings.Contains(string(resumed.Buffer()), "echo: after")
	})
}

func TestTernSwitchRoundTripAndRecovery(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI)
	in.TernChat, in.StartSide = true, SideACP
	sent := false
	in.InitialPromptSent = &sent
	in.InitialPrompt = func(string) (string, error) { return "first", nil }
	s := h.create(in)
	id := s.Info().ID
	waitFor(t, "initial prompt", func() bool {
		return strings.Contains(string(s.Buffer()), "echo: first") && !tuiBusy(s.Info())
	})
	h.waitEligible(id)
	sid := h.record(id).AgentSessionID
	if !sent || sid == "" {
		t.Fatalf("initial prompt sent=%v, agent session=%q", sent, sid)
	}
	check := func(active bool) {
		t.Helper()
		m, rec := h.svc.Metadata(id), h.record(id)
		if m == nil || !m.TernChat || m.Mode.UsesSurface() != active || !m.Mode.UsesPTY() || m.To != "" || m.AgentSessionID == nil || *m.AgentSessionID != sid {
			t.Fatalf("metadata for enhanced=%v: %+v", active, m)
		}
		if !rec.TernChat || rec.TernActive != active || rec.Side != SideTUI || rec.AgentSessionID != sid || rec.PID <= 0 || rec.PID != s.Identity().PID || rec.State != StateActive {
			t.Fatalf("record for enhanced=%v: %+v", active, rec)
		}
	}
	check(true)
	generation := s.Info().Generation
	h.mustSwitch(id, SideACP)
	if s.Info().Generation != generation {
		t.Fatal("selecting enhanced chat twice restarted the run")
	}
	for _, to := range []Side{SideTUI, SideACP} {
		h.mustSwitch(id, to)
		check(to == SideACP)
		if s.Info().Generation == generation {
			t.Fatal("view switch reused terminal generation")
		}
		generation = s.Info().Generation
		waitFor(t, "resumed transcript", func() bool { return strings.Contains(string(s.Buffer()), "> first") })
		if to == SideTUI {
			tuiTurn(t, s, "second")
		} else {
			waitFor(t, "second turn", func() bool { return strings.Contains(string(s.Buffer()), "> second") })
		}
		h.waitEligible(id)
	}
	assertSingleWriter(t, h.store)
	h.restart()
	h.fast()
	s = h.mustResume(id, ResumeInput{Env: in.Env})
	check(true)
	waitFor(t, "saved conversation", func() bool { return strings.Contains(string(s.Buffer()), "> second") })
	if got := strings.Count(string(s.Buffer()), "> first"); got != 1 {
		t.Fatalf("first message appeared %d times", got)
	}
	h.closeSession(id)
	s = h.mustResume(id, ResumeInput{Env: in.Env, Side: SideTUI})
	check(false)
	waitFor(t, "explicit terminal resume", func() bool { return strings.Contains(string(s.Buffer()), "> second") })
	for _, method := range []string{acp.MethodSessionNew, acp.MethodSessionLoad, acp.MethodSessionResume, acp.MethodSessionPrompt} {
		if n := countCalls(t, h.store, method); n != 0 {
			t.Errorf("enhanced session made %d ACP %s calls", n, method)
		}
	}
	noViolations(t, h.store)
}

func TestTernInputAndUnsavedSwitch(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI, "FAKEAGENT_TURN_DELAY=150ms")
	in.TernChat, in.StartSide = true, SideACP
	s := h.create(in)
	id, pid := s.Info().ID, s.Identity().PID
	h.waitReason(id, ReasonNotListed)
	var unavailable *IneligibleError
	if _, err := h.switchTo(id, SideTUI); !errors.As(err, &unavailable) || unavailable.Reason != ReasonNotListed || s.Identity().PID != pid {
		t.Fatalf("unsaved switch: %v, PID %d (was %d)", err, s.Identity().PID, pid)
	}
	if _, err := h.svc.Input(ctxT(t), id, session.InputRequest{ClientRequestID: rid(), Text: "automated", Submit: true}); !errors.Is(err, ErrWrongSide) {
		t.Fatalf("automated input: %v", err)
	}
	// A script dispatched just before an ANSI-to-enhanced switch must
	// still be refused by the newly installed run.
	if _, err := s.Input(ctxT(t), session.InputRequest{ClientRequestID: rid(), Text: "stale", Submit: true}); !errors.Is(err, session.ErrWrongInputDestination) {
		t.Fatalf("stale terminal input: %v", err)
	}
	if err := h.svc.ClearQueue(ctxT(t), id, rid()); !errors.Is(err, ErrWrongSide) {
		t.Fatalf("clear queue: %v", err)
	}
	if _, err := h.svc.Settings(ctxT(t), id); !errors.Is(err, ErrWrongSide) {
		t.Fatalf("settings: %v", err)
	}
	if err := h.svc.SetPermissionMode(ctxT(t), id, PermissionModeInput{ClientRequestID: rid(), Mode: PermissionAsk}); !errors.Is(err, ErrWrongSide) {
		t.Fatalf("permission mode: %v", err)
	}
	typeLine(t, s, strings.Repeat("long ", 80))
	waitFor(t, "terminal turn", func() bool { return tuiBusy(s.Info()) })
	if err := h.svc.Interrupt(ctxT(t), id, rid(), "script"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "terminal interrupt", func() bool { return strings.Contains(string(s.Buffer()), "[interrupted]") })
}

// Hide the executable for the target launch, then restore it for rollback.
// The real PTY start must fail before the old mode can reclaim the session.
type ternRestartAgent struct {
	agentprofile.Agent
	exe string
}

func (a ternRestartAgent) PrepareTUIResume(string, func(string) string, string) (bool, error) {
	from, to := a.exe, a.exe+".away"
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		from, to = to, from
	}
	return true, os.Rename(from, to)
}

func TestTernSwitchRollback(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI)
	in.TernChat, in.StartSide = true, SideACP
	exe := filepath.Join(t.TempDir(), omp.Name)
	copyFile(t, in.Cmd[0], exe)
	in.Cmd = []string{exe}
	h.svc.agents = agentprofile.NewRegistry(ternRestartAgent{Agent: omp.Agent, exe: exe})
	s := h.create(in)
	id, generation := s.Info().ID, s.Info().Generation
	tuiTurn(t, s, "saved")
	h.waitEligible(id)
	sid := h.record(id).AgentSessionID
	if _, err := h.switchTo(id, SideTUI); !errors.Is(err, ErrAgent) {
		t.Fatalf("failed target launch: %v", err)
	}
	waitFor(t, "rollback transcript", func() bool { return strings.Contains(string(s.Buffer()), "> saved") })
	if rec := h.record(id); rec.State != StateActive || !rec.TernActive || rec.AgentSessionID != sid || rec.PID != s.Identity().PID || s.Info().Generation == generation {
		t.Fatalf("rollback changed the saved session: %+v", rec)
	}
	if _, err := s.Input(ctxT(t), session.InputRequest{ClientRequestID: rid(), Text: "script"}); !errors.Is(err, session.ErrWrongInputDestination) {
		t.Fatalf("rollback lost enhanced mode: %v", err)
	}
	tuiTurn(t, s, "continued")
	assertSingleWriter(t, h.store)
}

func TestTernSwitchCancelAndFailedRestart(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI, "FAKEAGENT_IGNORE_INTERRUPT=1", "FAKEAGENT_TURN_DELAY=150ms")
	in.TernChat, in.StartSide = true, SideACP
	exe := filepath.Join(t.TempDir(), omp.Name)
	copyFile(t, in.Cmd[0], exe)
	in.Cmd = []string{exe}
	s := h.create(in)
	id, pid := s.Info().ID, s.Identity().PID
	tuiTurn(t, s, "saved")
	h.waitEligible(id)
	typeLine(t, s, strings.Repeat("slow ", 200))
	waitFor(t, "terminal turn", func() bool { return tuiBusy(s.Info()) })
	done := startSwitch(h, id, SideTUI)
	h.waitPhase(id, PhaseAwaitingChoice)
	if m := h.svc.Metadata(id); !m.Mode.UsesSurface() || m.To != contract.RuntimeTerminal || h.chatState(id).ForceSwitchNote == "" {
		t.Fatalf("missing enhanced-to-terminal confirmation: %+v", m)
	}
	if r := h.choose(id, ChoiceCancel); r.Side != SideACP {
		t.Fatalf("cancel returned %+v", r)
	}
	if out := <-done; out.err != nil || out.result.Side != SideACP || s.Identity().PID != pid {
		t.Fatalf("cancel replaced the enhanced run: %+v", out)
	}
	done = startSwitch(h, id, SideTUI)
	h.waitPhase(id, PhaseAwaitingChoice)
	// The probe succeeded. Losing the executable now prevents both the
	// target and the rollback from starting, leaving the original mode saved.
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	h.choose(id, ChoiceForce)
	if out := <-done; !errors.Is(out.err, ErrAgent) {
		t.Fatalf("unexpected restart result: %+v", out)
	}
	if rec := h.record(id); rec.State != StateInterrupted || rec.PID != 0 || !rec.TernActive || rec.AgentSessionID == "" || rec.Activity != "switching" {
		t.Fatalf("unrecoverable restart: %+v", rec)
	}
}
