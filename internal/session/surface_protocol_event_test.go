package session

import (
	"bytes"
	"os"
	"testing"
)

// Reduced from omp 19.8.6 with an isolated local provider and always-ask.
// Approval for the session is a list choice, not the Approve button.
func TestTernApprovalScopeAndStreaming(t *testing.T) {
	data, err := os.ReadFile("testdata/tern-approval.tsp")
	if err != nil {
		t.Fatal(err)
	}
	p := newTernPeer()
	const approve = `{"ev":"action","sf":"s:1","id":"dock/composer/approval/0/actions/approve","act":"approve"}`
	const editor = `{"ev":"focus","sf":"s:1","id":"dock/composer/composer/line/input"}`
	var shown uint64
	for line := range bytes.Lines(data) {
		p.send(string(bytes.TrimSpace(line)))
		if bytes.Contains(line, []byte("Approve bash for this session")) {
			shown = p.revision
			p.event(t, shown, approve, true)
			p.event(t, shown, `{"ev":"action","sf":"s:1","id":"dock/composer/approval/0/actions/approve","act":"always"}`, false)
			p.event(t, shown, `{"ev":"select","sf":"s:1","id":"dock/composer/approval/0/choices","item":"dock/composer/approval/0/choices/session"}`, true)
			p.event(t, shown, editor, false)
		}
	}
	if shown == 0 || len(p.replies) != 1 {
		t.Fatalf("failed to load approval flow: %v", p.replies)
	}
	p.event(t, shown, approve, false)
	p.event(t, p.revision, approve, false)
	p.event(t, p.revision, editor, true)
	body := p.snapshot()[1].Body
	if bytes.Contains(body, []byte("approval/0")) || !bytes.Contains(body, []byte(`## Verification\n\nThe output is **webmux-tern**.`)) {
		t.Fatal("reconnection lost the streamed answer or restored a spent approval")
	}
}

func TestTernCreditsAndSurfaceInstances(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame)
	first := p.revision
	p.send(`f;{"sf":"s:1","s":3,"ops":[]}`)
	const ack1 = `{"ev":"ack","sf":"s:1","s":1}`
	const ack3 = `{"ev":"ack","sf":"s:1","s":3}`
	p.event(t, first, ack3, false)
	p.event(t, p.revision, `{"ev":"ack","sf":"s:1","s":2}`, false)
	p.event(t, first, ack1, true)
	p.event(t, p.revision, ack1, false)
	if bytes.Contains(p.snapshot()[1].Body, []byte(`"acked":true`)) {
		t.Fatal("lost unconfirmed credit on replay")
	}
	p.event(t, p.revision, ack3, true)
	if !bytes.Contains(p.snapshot()[1].Body, []byte(`"acked":true`)) {
		t.Fatal("replay would ask for acknowledged credit")
	}
	p.send(ternOpenCommand, ternOpenFrame)
	p.event(t, first, ack1, false)
	p.event(t, p.revision, ack1, true)
	p.send(`o;{"id":"s:1","listen":false}`, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["del","missing"]]}`)
	p.event(t, p.revision, ack1, false)
	p.event(t, p.revision, `{"ev":"focus","sf":"s:1","id":"ed"}`, false)
	if len(p.replies) != 1 {
		t.Fatal("sent errors to non-listening document")
	}
}

func TestTernScreenCoverAndExit(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame)
	const focus = `{"ev":"focus","sf":"s:1","id":"ed"}`
	p.send(`o;{"id":"s:2","mode":"screen"}`, `f;{"sf":"s:1","s":2,"ops":[["text","ed","append","covered"]]}`)
	p.event(t, p.revision, focus, false)
	p.event(t, p.revision, `{"ev":"ack","sf":"s:1","s":2}`, true)
	p.send(`f;{"sf":"s:2","s":1,"ops":[["suspend"]]}`)
	p.event(t, p.revision, focus, true)
	p.send(`f;{"sf":"s:2","s":2,"ops":[["resume"]]}`)
	p.event(t, p.revision, focus, false)
	p.read([]byte("\x1b[?1049h"))
	p.send(`o;{"id":"alt","mode":"screen"}`)
	if len(p.snapshot()) != 1 || !bytes.Contains(p.snapshot()[0].Body, []byte("alt")) {
		t.Fatal("main buffer leaked through alternate screen")
	}
	p.read([]byte("\x1b[?1049l"))
	restored := p.snapshot()
	if len(restored) != 4 || restored[3].Verb != "f" || !bytes.Contains(restored[3].Body, []byte(`"sf":"s:2"`)) || len(p.replies) != 2 {
		t.Fatal("lost main screen or failed to notify alternate surface removal")
	}
	p.send(`x;{"id":"s:2"}`)
	p.event(t, p.revision, focus, true)
	if !bytes.Contains(p.snapshot()[1].Body, []byte("covered")) {
		t.Fatal("editing covered inline failed")
	}
	p.finish(p.publish)
	p.event(t, p.revision, focus, false)
	closed := p.snapshot()
	if len(closed) != 3 || closed[2].Verb != "x" || !bytes.Contains(closed[1].Body, []byte("main")) || bytes.Contains(closed[1].Body, []byte("dock")) || bytes.Contains(closed[1].Body, []byte("focus")) {
		t.Fatal("exit did not retain just the read-only transcript")
	}
}

func TestTernPromptAndResetStopReplies(t *testing.T) {
	for _, reset := range []string{"\x1b]133;A\a", "\x1b]133;A;cl=m\x1b\\", "\x1bc"} {
		p := newTernPeer()
		p.send(ternHello, ternOpenCommand, ternOpenFrame, "f;c=old;m=1;{")
		for _, b := range []byte(reset) {
			p.read([]byte{b})
		}
		p.event(t, p.revision, `{"ev":"ack","sf":"s:1","s":1}`, false)
		p.send("f;c=old;}", ternOpenFrame)
		if len(p.replies) != 1 || len(p.snapshot()) != 0 || p.grid.String() != reset || len(p.published[len(p.published)-1]) != 0 {
			t.Fatalf("stale state after %q", reset)
		}
		p.send(ternHello, ternOpenCommand, ternOpenFrame)
		if len(p.replies) != 2 || len(p.snapshot()) != 2 {
			t.Fatal("fresh hello inherited interrupted fragment")
		}
	}
}

func TestTernInteractionsMustMatchRenderedTargets(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[
		["add","approve","main",null,{"id":"approve","k":"tool","p":{"status":"ask","confirm":"scopes","ask":{"scopes":[{"id":"once"}]}}}],
		["add","model","dock",null,{"id":"model","k":"row","p":{"actions":{"click":"model=fast"}}}],
		["add","list","main",null,{"id":"list","k":"list","c":[{"id":"ok","k":"item"},{"id":"no","k":"item","p":{"disabled":true}}]}]]}`)
	approval := `{"ev":"action","sf":"s:1","id":"approve","act":"allow","value":"once"}`
	rev := p.revision
	p.event(t, rev, approval, true)
	p.event(t, rev, `{"ev":"action","sf":"s:1","id":"model","act":"model","value":"fast"}`, true)
	p.event(t, rev, `{"ev":"select","sf":"s:1","id":"list","item":"ok"}`, true)
	p.event(t, rev, `{"ev":"theme","dark":true}`, true)
	p.event(t, rev, `{"ev":"resize","sf":"s:1","cols":60,"cell":{"w":8.5,"h":16},"visible":true}`, true)
	for _, event := range []string{
		`{"ev":"action","sf":"s:1","id":"model","act":"model","value":"other"}`,
		`{"ev":"action","sf":"s:1","id":"approve","act":"allow","value":"always"}`,
		`{"ev":"action","sf":"s:1","id":"approve","act":"always","value":"once"}`,
		`{"ev":"action","sf":"s:1","id":"approve","act":"allow","value":"once","text":"extra"}`,
		`{"ev":"select","sf":"s:1","id":"list","item":"no"}`,
		`{"ev":"select","sf":"s:1","id":"list","item":"ed"}`,
		`{"ev":"send","sf":"s:1","id":"ed","text":"test"}`,
		`{"ev":"focus","sf":"s:1","id":"model"}`,
		`{"ev":"resize","sf":"s:1","cols":0,"cell":{"w":8,"h":16},"visible":true}`,
	} {
		p.event(t, rev, event, false)
	}
	p.send(`f;{"sf":"s:1","s":3,"ops":[["set","approve",{"title":"new request"}]]}`)
	p.event(t, rev, approval, false)
	p.send(`f;{"sf":"s:1","s":4,"ops":[["set","approve",{"status":"done"}]]}`)
	p.event(t, p.revision, approval, false)
}

func TestTernMessageMenu(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","main/3","main",null,{"id":"main/3","k":"card","p":{"actions":{"hold":[{"id":"edit-turn","label":"Edit & resend"},{"id":"fork-turn","label":"Fork from here","disabled":true}]}}}]]}`)
	const edit = `{"ev":"action","sf":"s:1","id":"main/3","act":"edit-turn"}`
	p.event(t, p.revision, edit, true)
	p.event(t, p.revision, `{"ev":"action","sf":"s:1","id":"main/3","act":"fork-turn"}`, false)
	p.send(`f;{"sf":"s:1","s":3,"ops":[["del","main/3"]]}`)
	p.event(t, p.revision, edit, false)
}

func TestTernPickerAndPreferences(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","pick","layer",null,{"id":"pick","k":"picker","p":{"items":[{"id":"m1"},{"id":"m2"}],"order":["m1"],"actions":[{"id":"assign"}]}}]]}`)
	p.event(t, p.revision, `{"ev":"activate","sf":"s:1","id":"pick","item":"m1"}`, true)
	p.event(t, p.revision, `{"ev":"activate","sf":"s:1","id":"pick","item":"m2"}`, false)
	p.event(t, p.revision, `{"ev":"action","sf":"s:1","id":"pick","act":"assign"}`, true)
	p.event(t, p.revision, `{"ev":"focus","sf":"s:1","id":"ed"}`, false)
	p.send(`f;{"sf":"s:1","s":3,"ops":[["del","pick"],["add","settings","layer",null,{"id":"settings","k":"prefs","p":{"pages":[{"id":"appearance"}],"sections":[{"id":"theme","rows":[{"id":"theme.dark","control":{"k":"choice","options":[{"value":"titanium"}]}}]}]}}]]}`)
	p.event(t, p.revision, `{"ev":"action","sf":"s:1","id":"settings","act":"page","value":"appearance"}`, true)
	p.event(t, p.revision, `{"ev":"change","sf":"s:1","id":"settings","item":"theme.dark","value":"titanium"}`, true)
	p.event(t, p.revision, `{"ev":"change","sf":"s:1","id":"settings","item":"theme.dark","value":"other"}`, false)
}
