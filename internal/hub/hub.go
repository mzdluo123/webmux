package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/wire"
)

func validClientID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func validGeneration(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			continue
		}
		return false
	}
	return true
}

// AttachOptions reads the optional client identity and resume point from the
// terminal WebSocket query. Malformed values are dropped, never rejected:
// an anonymous client simply observes or replays in full.
func AttachOptions(q url.Values) session.AttachOptions {
	var o session.AttachOptions
	o.Surface = q.Get("tsp") == "1"
	if client := q.Get("client"); validClientID(client) {
		o.Client = client
	}
	label := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, q.Get("label"))
	if runes := []rune(strings.TrimSpace(label)); len(runes) > 40 {
		o.Label = string(runes[:40])
	} else {
		o.Label = string(runes)
	}
	generation := q.Get("generation")
	offset, err := strconv.ParseUint(q.Get("offset"), 10, 64)
	if err == nil && validGeneration(generation) {
		o.Resume = &session.ResumePoint{Generation: generation, Offset: offset}
	}
	return o
}

type submission struct {
	contract.SubmissionHeader
	body   []byte
	submit []byte
}

// parseSubmission splits a 0x03 payload: a JSON header line, then the body
// bytes followed by the submit key bytes. Terminal bytes never enter JSON.
func parseSubmission(p []byte) (*submission, bool) {
	header, rest, found := bytes.Cut(p, []byte{'\n'})
	var item submission
	if !found || json.Unmarshal(header, &item.SubmissionHeader) != nil || !validClientID(item.ID) {
		return nil, false
	}
	if item.BodyBytes < 0 || item.BodyBytes > len(rest) || len(rest) == 0 {
		return &item, false
	}
	item.body, item.submit = rest[:item.BodyBytes], rest[item.BodyBytes:]
	return &item, true
}

// Buffer input bursts while the PTY writer drains; overflow disconnects a
// connection whose backlog exceeds either message slots or queued bytes.
const (
	terminalInputQueueCapacity = 256
	terminalInputQueueBytes    = 2 << 20
)

type input struct {
	surface bool
	data    []byte
	reply   bool
	submit  *submission
	query   []string
}

func (in input) bytes() int64 {
	n := int64(len(in.data))
	if in.submit != nil {
		n += int64(len(in.submit.body)) + int64(len(in.submit.submit))
	}
	for _, id := range in.query {
		n += int64(len(id))
	}
	return n
}

// jsonFrame encodes a JSON control frame. Its value is a contract type,
// which archtest rule R8 checks at every call.
func jsonFrame(kind byte, v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return contract.Frame(kind, data), nil
}

var errInvalidMessage = errors.New("invalid session message")

// encode rejects malformed payloads instead of dropping them or choosing one
// arbitrarily. Raw bytes remain shared; only typed control payloads are encoded.
func encode(m session.Message, contributions ...Options) (frame []byte, exit bool, err error) {
	return encodeWith(m, options(contributions))
}

func encodeWith(m session.Message, contribution Options) (frame []byte, exit bool, err error) {
	if !m.Valid() {
		return nil, false, errInvalidMessage
	}
	switch {
	case m.Frame != nil:
		return m.Frame, false, nil
	case m.Info != nil:
		frame, err = jsonFrame(contract.FrameState, contribution.project(*m.Info))
	case m.Exit != nil:
		frame, err = jsonFrame(contract.FrameExit, contract.ExitFrame{ExitCode: *m.Exit})
		exit = true
	case m.Position != nil:
		frame, err = jsonFrame(contract.FramePosition, wire.StreamPosition(*m.Position))
	case m.Submission != nil:
		frame, err = jsonFrame(contract.FrameSubmission, wire.SubmissionStatus(*m.Submission))
	case m.Control != nil:
		frame, err = jsonFrame(contract.FrameControl, wire.ControlState(*m.Control))
	}
	return frame, exit, err
}

func Write(ctx context.Context, c MessageConn, kind MessageType, p []byte) error {
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(deadline, kind, p)
}

// movedReason is the 4409 close reason; it names the view the session is
// on or moving to (terminal or chat).
func movedReason(side string) string {
	if side == "" {
		return "session moved"
	}
	return "session moved: " + side
}

// Attach owns the only data writer. Its reader is cancelled and joined on all
// exits. Optional view policy is prebound by the composition root.
func Attach(ctx context.Context, s *session.Session, c MessageConn, o session.AttachOptions, deflateReplay bool, contributions ...Options) {
	contribution := options(contributions)
	sessionID := s.ID()
	if contribution.Terminal != nil {
		if allowed, destination := contribution.Terminal(sessionID); !allowed {
			_ = c.Close(contract.CloseMoved, movedReason(destination))
			return
		}
	}
	sub, err := s.AttachClient(o)
	if err != nil {
		if errors.Is(err, session.ErrSurfaceClient) {
			_ = c.Close(1003, err.Error())
			return
		}
		_ = c.Close(contract.CloseMoved, movedReason(""))
		return
	}
	defer s.Detach(sub)
	// Recheck after registration: a view move may have detached the old
	// subscribers between the first gate and AttachClient. A later move
	// includes this subscriber, so these two checks close that window.
	if contribution.Terminal != nil {
		if allowed, destination := contribution.Terminal(sessionID); !allowed {
			_ = c.Close(contract.CloseMoved, movedReason(destination))
			return
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	c.SetReadLimit(1024 * 1024)
	readerDone := make(chan struct{})
	inputDone := make(chan struct{})
	var queuedBytes atomic.Int64
	inputs := make(chan input, terminalInputQueueCapacity)
	go func() {
		defer close(inputDone)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case item := <-inputs:
				queuedBytes.Add(-item.bytes())
				if item.surface {
					var event contract.SurfaceEvent
					if json.Unmarshal(item.data, &event) == nil && s.WriteSurfaceEvent(ctx, sub, event) != nil {
						return
					}
				} else if item.query != nil {
					// A correlated missing status fences earlier PTY writes on
					// this input lane without claiming terminal control.
					s.QuerySubmissions(sub, item.query)
				} else if item.submit != nil {
					// A received submission finishes even if this connection
					// drops: its status stays queryable, and the PTY write
					// remains bounded by the write deadline and session exit.
					submit := item.submit
					s.Submit(context.WithoutCancel(ctx), sub, submit.ID, submit.Generation, submit.body, submit.submit)
					if ctx.Err() != nil {
						return
					}
				} else if s.WriteInput(ctx, item.data, item.reply) != nil {
					return
				}
			}
		}
	}()
	enqueue := func(item input) bool {
		size := item.bytes()
		if queuedBytes.Add(size) > terminalInputQueueBytes {
			queuedBytes.Add(-size)
			cancel()
			return false
		}
		select {
		case inputs <- item:
			return true
		case <-ctx.Done():
			queuedBytes.Add(-size)
		default:
			queuedBytes.Add(-size)
			cancel()
		}
		return false
	}
	go func() {
		defer close(readerDone)
		defer cancel()
		for {
			kind, p, err := c.Read(ctx)
			if err != nil {
				return
			}
			if kind != MessageBinary || len(p) == 0 {
				continue
			}
			switch p[0] {
			case contract.FrameInput:
				// User input takes control.
				s.Claim(sub)
				if !enqueue(input{data: p[1:]}) {
					return
				}
			case contract.FrameSurfaceEvent:
				if o.Surface && !enqueue(input{data: p[1:], surface: true}) {
					return
				}
			case contract.FrameReply:
				// Every attached xterm answers the same device queries; only
				// the responsible connection's answers reach the PTY, and
				// answering never takes control.
				if s.Responds(sub) && !enqueue(input{data: p[1:], reply: true}) {
					return
				}
			case contract.FrameResize:
				var size contract.TerminalResize
				// Observers render the controller's grid and never resize it.
				if json.Unmarshal(p[1:], &size) == nil {
					_ = s.ResizeFrom(sub, size.Cols, size.Rows)
				}
			case contract.FrameReplay:
				s.Replay(sub)
			case contract.FrameSubmit:
				item, ok := parseSubmission(p[1:])
				if !ok {
					if item != nil {
						s.SendSubmissionStatus(sub, session.SubmissionStatus{ID: item.ID, State: session.SubmissionFailed, Error: "invalid"})
					}
					continue
				}
				s.Claim(sub)
				if !enqueue(input{submit: item}) {
					return
				}
			case contract.FrameQuery:
				var query contract.SubmissionQuery
				if json.Unmarshal(p[1:], &query) != nil || len(query.IDs) > 64 {
					continue
				}
				ids := query.IDs[:0]
				for _, id := range query.IDs {
					if validClientID(id) {
						ids = append(ids, id)
					}
				}
				if len(ids) > 0 && !enqueue(input{query: ids}) {
					return
				}
			case contract.FrameClaim:
				s.Claim(sub)
			}
		}
	}()
	defer func() {
		cancel()
		_ = c.CloseNow()
		<-readerDone
		<-inputDone
	}()
	writeMessages(ctx, c, sub, deflateReplay, contribution)
}
