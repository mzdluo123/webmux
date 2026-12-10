package hub

import (
	"bytes"
	"compress/flate"
	"context"
	"io"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/session"
)

// Output pacing. An idle connection sends output at once, so a keystroke echo
// never waits for later bytes. While a burst flows, such as a TUI repainting
// its whole transcript after a resize, frames are spaced about one display
// frame apart: output is combined until the burst pauses for outputQuietGap,
// the frame deadline passes, the frame reaches maxOutputFrame, or a control
// message must keep its place. The browser then parses and paints a redraw in
// a few large frames instead of hundreds of fragments.
//
// A replay is exempt: it is one bounded transfer the client waits for, so its
// frames go out as fast as the connection takes them, and the first live
// output after it is not delayed either. When the client asked for it and the
// WebSocket itself is not compressed, the snapshot frame is DEFLATEd here, which
// is what shortens a restore over a slow or high-latency link.
const (
	maxOutputFrame      = 1 + 64*1024
	outputFrameInterval = 16 * time.Millisecond
	outputQuietGap      = 4 * time.Millisecond
	replayDeflateMin    = 512
)

var deflaters = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(nil, flate.DefaultCompression)
	return w
}}

// deflateFrame wraps frame in a FrameDeflate frame, or returns it unchanged
// when it is small or does not shrink.
func deflateFrame(frame []byte) []byte {
	if len(frame) < replayDeflateMin {
		return frame
	}
	buf := bytes.NewBuffer(make([]byte, 1, len(frame)/2))
	buf.Bytes()[0] = contract.FrameDeflate
	w := deflaters.Get().(*flate.Writer)
	w.Reset(buf)
	_, err := w.Write(frame)
	if err == nil {
		err = w.Close()
	}
	w.Reset(io.Discard)
	deflaters.Put(w)
	if err != nil || buf.Len() >= len(frame) {
		return frame
	}
	return buf.Bytes()
}

// writeMessages is the sole terminal data writer, including aggregation.
func writeMessages(ctx context.Context, c MessageConn, sub *session.Subscriber, deflateReplay bool, contributions ...Options) {
	contribution := options(contributions)
	var pending session.Message
	var hasPending bool
	var combinedBuffer []byte
	var lastOutput time.Time
	// replaying holds from a position frame to the state frame that ends a
	// replay; both are queued under one lock, so nothing else lies between.
	var replaying bool
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	for {
		var m session.Message
		if hasPending {
			m = pending
			pending = session.Message{}
			hasPending = false
		} else {
			select {
			case <-ctx.Done():
				return
			case <-sub.Slow:
				_ = c.Close(StatusSlowClient, "slow client")
				return
			case m = <-sub.Out:
				sub.Release(m)
			}
		}
		if m.Moved != nil {
			_ = c.Close(contract.CloseMoved, movedReason(*m.Moved))
			return
		}
		frame, exit, err := encodeWith(m, contribution)
		if err != nil {
			_ = c.Close(StatusInternalError, "invalid session message")
			return
		}
		switch {
		case m.Position != nil:
			replaying = true
			lastOutput = time.Time{}
		case m.Info != nil:
			replaying = false
		}
		output := m.Frame != nil && frame[0] == contract.FrameOutput
		if output && len(frame) < maxOutputFrame {
			var deadline time.Time
			if since := time.Since(lastOutput); !replaying && since < outputFrameInterval {
				deadline = lastOutput.Add(outputFrameInterval)
			}
			var ok bool
			frame, combinedBuffer, pending, hasPending, ok = collectOutput(ctx, c, sub, frame, combinedBuffer, deadline, timer)
			if !ok {
				return
			}
		}
		if replaying && deflateReplay && m.Frame != nil && frame[0] == contract.FrameSnapshot {
			frame = deflateFrame(frame)
		}
		if Write(ctx, c, MessageBinary, frame) != nil {
			_ = c.Close(StatusSlowClient, "write timeout")
			return
		}
		if output && !replaying {
			lastOutput = time.Now()
		}
		if exit {
			_ = c.Close(StatusSessionExited, "session exited")
			return
		}
	}
}

// collectOutput appends further output to first. Queued output is always
// taken; with a deadline it also waits for more until the burst goes quiet.
// Single uncoalesced frames are returned without copying into combinedBuffer.
func collectOutput(ctx context.Context, c MessageConn, sub *session.Subscriber, first, combinedBuffer []byte, deadline time.Time, timer *time.Timer) (frame, buf []byte, next session.Message, hasNext, ok bool) {
	combined := first
	copied := false
	for len(combined) < maxOutputFrame {
		var m session.Message
		select {
		case m = <-sub.Out:
		case <-ctx.Done():
			return nil, combinedBuffer, next, false, false
		case <-sub.Slow:
			_ = c.Close(StatusSlowClient, "slow client")
			return nil, combinedBuffer, next, false, false
		default:
			wait := min(outputQuietGap, time.Until(deadline))
			if deadline.IsZero() || wait <= 0 {
				return combined, combinedBuffer, next, false, true
			}
			timer.Reset(wait)
			select {
			case m = <-sub.Out:
				timer.Stop()
			case <-timer.C:
				return combined, combinedBuffer, next, false, true
			case <-ctx.Done():
				timer.Stop()
				return nil, combinedBuffer, next, false, false
			case <-sub.Slow:
				timer.Stop()
				_ = c.Close(StatusSlowClient, "slow client")
				return nil, combinedBuffer, next, false, false
			}
		}
		sub.Release(m)
		if !m.Valid() || m.Frame == nil || m.Frame[0] != contract.FrameOutput || len(combined)+len(m.Frame)-1 > maxOutputFrame {
			return combined, combinedBuffer, m, true, true
		}
		if !copied {
			if combinedBuffer == nil {
				combinedBuffer = make([]byte, 0, maxOutputFrame)
			}
			combined = append(combinedBuffer[:0], first...)
			copied = true
		}
		combined = append(combined, m.Frame[1:]...)
	}
	return combined, combinedBuffer, next, false, true
}
