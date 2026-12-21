package session

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/contract"
)

// ErrSurfaceClient rejects a viewer that cannot return surface credits.
var ErrSurfaceClient = errors.New("此会话需要支持增强聊天的 WebMux 客户端")

type surfaceMessage = contract.SurfaceMessage

// readSurface separates the two streams before computing grid offsets. The
// probe and a following grid DA1 must enter the same reply queue in order.
func (s *Session) readSurface(r *run, p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.surface.cols = s.info.Cols
	r.surface.feed(p, func(grid []byte) {
		s.gridLocked(r, grid, Message{})
	}, s.queueSurfaceReplyLocked, s.publishSurfaceLocked)
}

func surfaceHello(reply []byte) bool {
	return bytes.HasPrefix(reply, []byte("\x1b_tsp;r;"))
}

func (s *Session) queueSurfaceReplyLocked(reply []byte) {
	// Reserve a place for hello even after a long batch of device probes.
	if len(s.replies) == maxPendingReplies && surfaceHello(reply) {
		s.replies = append(s.replies, reply)
		return
	}
	s.queueReplyLocked(reply)
}

func (s *Session) surfaceFrameLocked(kind string, messages []surfaceMessage) Message {
	frame, err := (contract.SurfaceFrame{
		Generation: s.info.Generation, Revision: s.run.surface.revision,
		Kind: kind, Messages: messages,
	}).Binary()
	if err != nil {
		// The protocol decoder supplies only valid JSON. A broken frame
		// must close the stream rather than silently skip a revision.
		return Message{}
	}
	return frameMessage(frame)
}

func (s *Session) publishSurfaceLocked(messages []surfaceMessage) {
	if len(messages) == 0 {
		s.discardSurfaceRepliesLocked()
	}
	s.info.LastActiveAt = time.Now()
	s.info.Status = s.outputStatusLocked()
	if len(s.subs) > 0 {
		s.broadcastLocked(s.surfaceFrameLocked("delta", messages))
	}
}

func (s *Session) discardSurfaceRepliesLocked() {
	s.replies = slices.DeleteFunc(s.replies, func(reply []byte) bool {
		return bytes.HasPrefix(reply, []byte("\x1b_tsp;"))
	})
	s.hasReplies.Store(len(s.replies) > 0)
}

func (s *Session) sendSurfaceSnapshotLocked(sub *Subscriber, h *surfaceHost) {
	if !sub.failed {
		m := s.surfaceFrameLocked("snapshot", h.snapshot())
		m.replay = true
		s.enqueueLocked(sub, m)
	}
}

// WriteSurfaceEvent serializes a controller's event with keyboard input. Check
// ownership, generation and action bindings after the potentially long wait.
func (s *Session) WriteSurfaceEvent(ctx context.Context, sub *Subscriber, e contract.SurfaceEvent) error {
	s.mu.Lock()
	r := s.run
	s.mu.Unlock()
	if r == nil || r.surface == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.lifetime.Done():
		return nil
	case <-r.inputGate:
	}
	defer func() { r.inputGate <- struct{}{} }()
	if err := s.flushRepliesGated(ctx, r); err != nil {
		return err
	}
	s.mu.Lock()
	_, attached := s.subs[sub]
	if !attached || s.controlSub != sub || s.run != r || s.info.Generation != e.Generation || r.moved || r.killed || r.lifetime.Err() != nil || ctx.Err() != nil {
		s.mu.Unlock()
		return nil
	}
	p, ok := r.surface.validate(e.Event, e.Revision)
	s.mu.Unlock()
	if !ok {
		return nil
	}
	// Once accepted, a disconnect cannot withdraw an acknowledged credit.
	writeCtx, stop := context.WithTimeout(r.lifetime, 10*time.Second)
	defer stop()
	_, err := s.writeGated(writeCtx, r, inputReply, p)
	return err
}
