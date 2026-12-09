package hybrid

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/acp"
	"github.com/rainchan/webmux/internal/agent/agy"
	"github.com/rainchan/webmux/internal/agent/kimi"
	"github.com/rainchan/webmux/internal/agent/omp"
)

func TestAgyFormElicitationMultiSelect(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	s := h.create(h.input(agy.Name, SideACP, "FAKEAGENT_ELICIT=1"))
	id := s.Info().ID
	st := h.follow(id)
	prompt(t, h, id, "ask me")
	events := st.until("form request", hasKind(EventRequest))
	req := events[len(events)-1].Request
	if req.Kind != RequestForm || req.Form == nil || !req.Form.Supported || req.Form.Message != "The agent has 3 questions." {
		t.Fatalf("request %+v, form %+v", req, req.Form)
	}
	var q2 *FormField
	for i := range req.Form.Fields {
		if req.Form.Fields[i].Name == "q2" {
			q2 = &req.Form.Fields[i]
		}
	}
	if q2 == nil || q2.Type != "array" || !slices.Equal(q2.Enum, []string{"lint", "unit", "e2e"}) {
		t.Fatalf("q2 field %+v", q2)
	}
	err := h.svc.Answer(ctxT(t), id, rid(), req.RequestID, Answer{
		Outcome: acp.ElicitAccept,
		Content: map[string]any{
			"q1": "staging",
			"q2": []string{"lint", "e2e"},
			"q3": "ship it",
		},
	})
	if err != nil {
		t.Fatalf("answer elicitation: %v", err)
	}
	events = st.until("turn end", hasKind(EventTurnEnd))
	var reply strings.Builder
	for _, e := range events {
		if e.Kind == EventMessage && e.Message.Role == RoleAgent {
			reply.WriteString(e.Message.Text)
		}
	}
	if got := reply.String(); !strings.Contains(got, "(q1=staging q2=[lint e2e] q3=ship it)") {
		t.Fatalf("agent reply %q", got)
	}
}

func TestAgyRoundTripAndConfigReapply(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(agy.Name, SideTUI)
	in.Cmd = append(in.Cmd, "--dangerously-skip-permissions", "--mode", "plan")
	s := h.create(in)
	id := s.Info().ID
	if cmd := s.Info().Cmd; !slices.Contains(cmd, "--settings") || !slices.Contains(cmd, agy.TUISettingsJSON) {
		t.Fatalf("terminal command %q lacks injected --settings", cmd)
	}
	h.waitReason(id, ReasonNoSessionID)
	tuiTurn(t, s, "one")
	h.waitEligible(id)
	sid := *h.svc.Metadata(s.Info().ID).AgentSessionID
	if len(sid) != 36 {
		t.Fatalf("expected 36-char UUID session ID, got %q", sid)
	}

	result := h.mustSwitch(id, SideACP)
	if !slices.Equal(result.Unsupported, []string{"--mode"}) {
		t.Fatalf("unsupported %q, want [--mode]", result.Unsupported)
	}
	if got := h.replayedUsers(id); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("replay after first switch %q", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	for _, kv := range []struct{ id, val string }{{"model", "gemini-3.8-flash"}, {"thought_level", "low"}} {
		val := kv.val
		if err := h.svc.SetConfig(ctx, id, ConfigInput{ClientRequestID: rid(), ConfigID: kv.id, Value: &val}); err != nil {
			t.Fatalf("set config %s=%s: %v", kv.id, kv.val, err)
		}
	}

	chatTurn(t, h, id, "two")
	// Verify echoed user_message_chunk during active turn did not duplicate the user message.
	if got := h.replayedUsers(id); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("user messages after chat turn %q, want [one two]", got)
	}

	h.mustSwitch(id, SideTUI)
	waitFor(t, "resumed transcript", func() bool { return strings.Contains(string(s.Buffer()), "> two") })
	tuiTurn(t, s, "three")
	h.waitEligible(id)
	if got := *h.svc.Metadata(s.Info().ID).AgentSessionID; got != sid {
		t.Fatalf("resumed terminal session %s, want %s", got, sid)
	}

	h.mustSwitch(id, SideACP)
	if got := h.replayedUsers(id); !slices.Equal(got, []string{"one", "two", "three"}) {
		t.Fatalf("replay after round trip %q", got)
	}
	state := h.chatState(id)
	if configValue(state.Config, "model") != "gemini-3.8-flash" || configValue(state.Config, "thought_level") != "low" {
		t.Fatalf("config after cold load %+v, want gemini-3.8-flash and low", state.Config)
	}
	assertSingleWriter(t, h.store)
}

func TestAgyTUITitleContinuityAndRename(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(agy.Name, SideTUI)
	in.Name = ""
	dir := filepath.Base(resolved(t, in.Cwd))
	s := h.create(in)
	id := s.Info().ID
	if got := s.Info().Title; got != dir {
		t.Fatalf("initial placeholder title %q, want %q", got, dir)
	}

	tuiTurn(t, s, "fix sidebar")
	h.waitEligible(id)
	waitTitle(t, s, "agy: fix sidebar")

	typeLine(t, s, "/rename Custom Agy Title")
	waitTitle(t, s, "Custom Agy Title")

	// Even if session/list lags behind the live terminal OSC 2 title, a probe
	// or switch check must not regress the session title to the stale disk copy.
	typeLine(t, s, "/store-title Stale Disk Title")
	waitFor(t, "stored Stale Disk Title", func() bool { return strings.Contains(string(s.Buffer()), "stored title: Stale Disk Title") })

	h.mustSwitch(id, SideACP)
	waitTitle(t, s, "Custom Agy Title")
	if got := h.record(id).Title; got != "Custom Agy Title" {
		t.Fatalf("recorded title on chat side %q, want %q", got, "Custom Agy Title")
	}

	// Sync disk title again before switching back to TUI so agy resume opens it.
	h.mustSwitch(id, SideTUI)
	typeLine(t, s, "/rename Custom Agy Title")
	waitTitle(t, s, "Custom Agy Title")
	firstSID := *h.svc.Metadata(id).AgentSessionID

	// Forking into a new conversation that re-emits the same OSC 2 title must
	// keep that title instead of treating it as stale from the prior session.
	typeLine(t, s, "/fork")
	waitFor(t, "forked session ID", func() bool {
		meta := h.svc.Metadata(id)
		return meta != nil && meta.AgentSessionID != nil && *meta.AgentSessionID != firstSID
	})
	h.waitEligible(id)
	if got := s.Info().Title; got != "Custom Agy Title" {
		t.Fatalf("forked title %q, want %q", got, "Custom Agy Title")
	}

	forkedSID := *h.svc.Metadata(id).AgentSessionID
	typeLine(t, s, "/new")
	waitFor(t, "new session ID after fork", func() bool {
		meta := h.svc.Metadata(id)
		return meta != nil && meta.AgentSessionID != nil && *meta.AgentSessionID != forkedSID
	})
	waitTitle(t, s, dir)
	if got := h.record(id).Title; got != dir {
		t.Fatalf("recorded title after /new %q, want %q", got, dir)
	}
	tuiTurn(t, s, "next task")
	h.waitEligible(id)
	waitTitle(t, s, "agy: next task")
}

func TestStaleTerminalTitleClearedOnAgentSessionChange(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI)
	in.Name = ""
	dir := filepath.Base(resolved(t, in.Cwd))
	s := h.create(in)
	id := s.Info().ID

	tuiTurn(t, s, "first")
	h.waitEligible(id)
	firstSID := *h.svc.Metadata(id).AgentSessionID
	typeLine(t, s, "/osc-title First OMP Title")
	waitTitle(t, s, "First OMP Title")
	waitFor(t, "recorded terminal title", func() bool { return h.record(id).Title == "First OMP Title" })

	// omp /new switches agent session ID without emitting an empty OSC 2;
	// ClearTerminalTitleIf drops the previous session's window title on the
	// very same observe tick and resets the recorded title for recovery.
	typeLine(t, s, "/new")
	waitFor(t, "new agent session ID", func() bool {
		meta := h.svc.Metadata(id)
		return meta != nil && meta.AgentSessionID != nil && *meta.AgentSessionID != firstSID
	})
	if got := s.Info().Title; got != dir {
		t.Fatalf("title right after session ID change %q, want %q", got, dir)
	}
	if got := h.record(id).Title; got != dir {
		t.Fatalf("recorded title after /new %q, want %q", got, dir)
	}
	tuiTurn(t, s, "second")
	h.waitEligible(id)
	h.closeSession(id)
	resumed := h.mustResume(id, ResumeInput{Side: SideTUI, Env: in.Env})
	if got := resumed.Info().Title; got != dir {
		t.Fatalf("title after resuming untitled /new session %q, want %q", got, dir)
	}
}

func TestCandidateAgentPreservesLiveOSCTitleOnSwitch(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(kimi.Name, SideTUI)
	in.Name = ""
	s := h.create(in)
	id := s.Info().ID

	tuiTurn(t, s, "hello kimi")
	h.waitEligible(id)
	typeLine(t, s, "/store-title Stale Kimi Disk Title")
	waitFor(t, "stored Stale Kimi Disk Title", func() bool {
		return strings.Contains(string(s.Buffer()), "stored title: Stale Kimi Disk Title")
	})
	typeLine(t, s, "/osc-title Live Kimi Window Title")
	waitTitle(t, s, "Live Kimi Window Title")

	h.mustSwitch(id, SideACP)
	if got := s.Info().Title; got != "Live Kimi Window Title" {
		t.Fatalf("title after switching candidate agent to chat %q, want %q", got, "Live Kimi Window Title")
	}
	if got := h.record(id).Title; got != "Live Kimi Window Title" {
		t.Fatalf("recorded title after switching candidate agent to chat %q, want %q", got, "Live Kimi Window Title")
	}
}

func TestSessionListTitleFallbackWithoutOSC(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI)
	in.Name = ""
	s := h.create(in)
	id := s.Info().ID

	waitFor(t, "initial prompt", func() bool { return strings.Contains(string(s.Buffer()), "prompt> ") })
	typeLine(t, s, "/store-title Early Listed")
	waitFor(t, "stored Early Listed", func() bool { return strings.Contains(string(s.Buffer()), "stored title: Early Listed") })
	tuiTurn(t, s, "first")
	h.waitEligible(id)
	waitTitle(t, s, "Early Listed")

	typeLine(t, s, "/store-title Switched Listed")
	waitFor(t, "stored Switched Listed", func() bool { return strings.Contains(string(s.Buffer()), "stored title: Switched Listed") })
	h.mustSwitch(id, SideACP)
	waitTitle(t, s, "Switched Listed")

	h.mustSwitch(id, SideTUI)
	waitTitle(t, s, "Switched Listed")

	h.closeSession(id)
	resumed := h.mustResume(id, ResumeInput{Side: SideTUI, Env: in.Env})
	waitTitle(t, resumed, "Switched Listed")
}

func TestAgyNewSessionTitleAdoptedWhenHookOmitsTitleAndTitleArrivesLate(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(agy.Name, SideTUI, "FAKEAGENT_NO_OSC_TITLE=1", "FAKEAGENT_TURN_DELAY=200ms")
	in.Name = ""
	dir := filepath.Base(resolved(t, in.Cwd))
	s := h.create(in)
	id := s.Info().ID

	tuiTurn(t, s, "first")
	h.waitEligible(id)
	waitTitle(t, s, "agy: first")
	firstSID := *h.svc.Metadata(id).AgentSessionID

	// /new pre-emits a fresh conversation UUID while idle (not yet listed) and
	// clears the previous title.
	typeLine(t, s, "/new")
	waitFor(t, "new session ID after /new", func() bool {
		meta := h.svc.Metadata(id)
		return meta != nil && meta.AgentSessionID != nil && *meta.AgentSessionID != firstSID
	})
	h.waitReason(id, ReasonNotListed)
	waitTitle(t, s, dir)

	// Start a ~2.2s multi-word turn: fakeagent saves the conversation immediately
	// with an empty title and writes "agy: ..." only when the turn ends, while
	// omitting conversation_title from the title hook (matching real agy).
	const prompt = "delayed new title one two three four five six seven"
	beforeTurnProbes := countCalls(t, h.store, acp.MethodSessionList)
	typeLine(t, s, prompt)
	// The mid-turn probe lists the new session while it is still busy and untitled.
	h.waitEligible(id)
	if !tuiBusy(s.Info()) {
		t.Fatal("expected eligibility to be probed while the first turn after /new is still running")
	}
	// While the turn is still busy, titleRetries must not burn through extra probes.
	time.Sleep(4 * h.svc.timing.probeDelay)
	if midTurnProbes := countCalls(t, h.store, acp.MethodSessionList) - beforeTurnProbes; midTurnProbes > 1 {
		t.Fatalf("ran %d session/list probes while turn was still busy, want at most 1", midTurnProbes)
	}
	// Once the turn finishes and populates the title in session/list, the post-idle
	// title-refresh probe adopts it without regressing eligibility.
	want := "agy: " + prompt
	waitTitle(t, s, want)
	waitFor(t, "recorded delayed /new title", func() bool { return h.record(id).Title == want })
	if !h.chatState(id).Eligibility.Available {
		t.Fatalf("eligibility regressed after title refresh: %+v", h.chatState(id).Eligibility)
	}
}

func TestPostIdleDelayedTitleAdoptedWithoutNewOutput(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	h.svc.timing.probeDelay = 100 * time.Millisecond
	in := h.input(omp.Name, SideTUI)
	in.Name = ""
	dir := filepath.Base(resolved(t, in.Cwd))
	s := h.create(in)
	id := s.Info().ID

	tuiTurn(t, s, "first")
	h.waitEligible(id)
	waitFor(t, "idle after first turn", func() bool { return !tuiBusy(s.Info()) })
	if got := s.Info().Title; got != dir {
		t.Fatalf("untitled session title %q, want %q", got, dir)
	}
	sid := *h.svc.Metadata(id).AgentSessionID

	// Populate the stored session title on disk after the turn is already idle
	// (simulating async title generation finishing without any new PTY output).
	recordPath := filepath.Join(h.store, "sessions", sid+".json")
	raw, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["title"] = "Async Post-Idle Title"
	updated, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recordPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}

	waitTitle(t, s, "Async Post-Idle Title")
	waitFor(t, "recorded async post-idle title", func() bool { return h.record(id).Title == "Async Post-Idle Title" })
}

func TestAgyNewSessionRecoversTitleAfterTransientProbeError(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	h.svc.timing.probeDelay = 120 * time.Millisecond
	failMarker := filepath.Join(t.TempDir(), "fail-list-once")
	in := h.input(agy.Name, SideTUI, "FAKEAGENT_NO_OSC_TITLE=1", "FAKEAGENT_TURN_DELAY=1ms", "FAKEAGENT_FAIL_ONCE_FILE="+failMarker)
	in.Name = ""
	dir := filepath.Base(resolved(t, in.Cwd))
	s := h.create(in)
	id := s.Info().ID

	tuiTurn(t, s, "initial")
	h.waitEligible(id)
	waitTitle(t, s, "agy: initial")
	firstSID := *h.svc.Metadata(id).AgentSessionID

	typeLine(t, s, "/new")
	waitFor(t, "new session ID after /new", func() bool {
		meta := h.svc.Metadata(id)
		return meta != nil && meta.AgentSessionID != nil && *meta.AgentSessionID != firstSID
	})
	h.waitReason(id, ReasonNotListed)
	waitTitle(t, s, dir)

	if err := os.WriteFile(failMarker, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Finish a 1-word turn in ~2ms (well before the 120ms probeDelay) so the
	// first probe after /new runs after LastActiveAt stopped advancing, hits
	// failMarker, and can only recover via the bounded error retry.
	tuiTurn(t, s, "recovered")
	h.waitEligible(id)
	if _, err := os.Stat(failMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failMarker was not consumed by the probe: err=%v", err)
	}
	waitTitle(t, s, "agy: recovered")
	waitFor(t, "recorded recovered title", func() bool { return h.record(id).Title == "agy: recovered" })
}
