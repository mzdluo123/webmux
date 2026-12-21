//go:build linux || darwin

package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
)

const ternProbe = "\x1b_tsp;q;" + `{"q":"hello","v":[1],"app":"omp"}` + "\x1b\\"
const ternOpen = "\x1b_tsp;o;" + `{"id":"s:1","mode":"inline","role":"omp.session"}` + "\x1b\\" +
	"\x1b_tsp;f;" + `{"sf":"s:1","s":1,"ops":[["add","main","s:1",null,{"id":"main","k":"col","c":[{"id":"run","k":"button","p":{"text":"Run sample","actions":{"click":"run"}}}]}]]}` + "\x1b\\"

func TestTernHelloBeforeDA1(t *testing.T) {
	for _, attached := range []bool{false, true} {
		s, reader := replySession(t)
		r := s.run
		r.ring = ringRun(t, 4096).ring
		r.surface = newSurfaceHost(80, "omp")
		r.attached = attached
		s.info.Cols = 80
		for _, b := range []byte(ternProbe + "\x1b[c") {
			s.readSurface(r, []byte{b})
		}
		var response []byte
		if attached {
			response = primaryAttrsReply
		}
		if err := s.WriteInput(t.Context(), response, true); err != nil {
			t.Fatal(err)
		}
		_ = r.terminal.Close()
		got, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(got, []byte("\x1b_tsp;r;")) || !bytes.HasSuffix(got, append([]byte("\x1b\\"), primaryAttrsReply...)) || bytes.Count(got, primaryAttrsReply) != 1 || bytes.Count(got, []byte("tsp;r;")) != 1 {
			t.Fatalf("attached=%t, replies %q", attached, got)
		}
		if got := string(s.Buffer()); got != "\x1b[c" {
			t.Fatalf("grid contains surface bytes %q", got)
		}
	}
}

func TestTernProbeAfterDeviceBurst(t *testing.T) {
	s, _ := replySession(t)
	r := s.run
	r.ring = ringRun(t, 4096).ring
	r.surface = newSurfaceHost(80, "omp")
	for range maxPendingReplies {
		s.queueProbeReplyLocked()
	}
	s.readSurface(r, []byte(ternProbe+"\x1b[c"))
	if len(s.replies) != maxPendingReplies+2 || !bytes.HasPrefix(s.replies[maxPendingReplies], []byte("\x1b_tsp;r;")) || !bytes.Equal(s.replies[maxPendingReplies+1], primaryAttrsReply) {
		t.Fatal("startup burst displaced hello or its DA1 fence")
	}
}

func TestTernReplayAndControl(t *testing.T) {
	s, reader := replySession(t)
	s.subs = make(map[*Subscriber]struct{})
	s.info.Generation = "123456789abcdef0"
	s.info.Cols = 80
	r := s.run
	r.surface = newSurfaceHost(80, "omp")
	r.ring = ringRun(t, 8).ring
	s.readSurface(r, []byte(ternProbe+ternOpen+"0123456789"))
	if _, err := s.Attach(); !errors.Is(err, ErrSurfaceClient) {
		t.Fatalf("legacy attach: %v", err)
	}
	control := attached(s.AttachClient(AttachOptions{Client: "owner", Surface: true}))
	viewer := attached(s.AttachClient(AttachOptions{Client: "viewer", Surface: true, Resume: &ResumePoint{Generation: s.info.Generation, Offset: 10}}))
	for _, sub := range []*Subscriber{control, viewer} {
		if nextMessage(t, sub).Control == nil {
			t.Fatal("missing grid")
		}
		pos := nextMessage(t, sub).Position
		if pos == nil || pos.End != 10 || !pos.Truncated {
			t.Fatalf("grid offset: %+v", pos)
		}
		if sub == control {
			nextMessage(t, sub)
		}
		frame := nextMessage(t, sub).Frame
		var data contract.SurfaceFrame
		if len(frame) == 0 || frame[0] != contract.FrameSurface || json.Unmarshal(frame[1:], &data) != nil || data.Kind != "snapshot" || data.Revision != r.surface.revision || !bytes.Contains(frame, []byte("Run sample")) {
			t.Fatalf("snapshot: %q", frame)
		}
		if nextMessage(t, sub).Info == nil {
			t.Fatal("missing state after surface")
		}
	}
	act := contract.SurfaceEvent{Generation: s.info.Generation, Revision: r.surface.revision, Event: json.RawMessage(`{"ev":"action","sf":"s:1","id":"run","act":"run"}`)}
	write := func(sub *Subscriber, e contract.SurfaceEvent) {
		t.Helper()
		if err := s.WriteSurfaceEvent(t.Context(), sub, e); err != nil {
			t.Fatal(err)
		}
	}
	write(viewer, act)
	if !s.Claim(viewer) {
		t.Fatal("event took control")
	}
	write(control, act)
	old := act
	old.Generation = "old"
	write(viewer, old)
	write(viewer, act)
	ack := act
	ack.Event = json.RawMessage(`{"ev":"ack","sf":"s:1","s":1}`)
	write(viewer, ack)
	s.Replay(viewer)
	write(viewer, ack)
	_ = r.terminal.Close()
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(got, []byte("tsp;r;")) != 1 || bytes.Count(got, []byte("tsp;e;")) != 2 || bytes.Count(got, []byte(`"action"`)) != 1 || bytes.Count(got, []byte(`"ack"`)) != 1 {
		t.Fatalf("PTY input %q", got)
	}
}
