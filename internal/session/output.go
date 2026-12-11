package session

import (
	"context"
	"time"
)

// OutputPage is a bounded slice of retained raw PTY bytes. It is independent of
// rendering recovery and never attaches a client, redraws or claims control.
type OutputPage struct {
	Generation                       string
	Start, End, NextOffset           uint64
	Data                             []byte
	Reset, HistoryTruncated, Limited bool
}

func (s *Session) ReadOutput(resume *ResumePoint, limit int) (OutputPage, error) {
	if limit < 1 || limit > 65536 {
		return OutputPage{}, ErrInvalid
	}
	s.mu.Lock()
	r := s.run
	gen := s.info.Generation
	if r == nil {
		s.mu.Unlock()
		return OutputPage{}, ErrNoRun
	}
	if r.backend != nil {
		backend := r.backend
		s.mu.Unlock()
		wantAppend := resume != nil && resume.Generation == gen
		from := uint64(0)
		if wantAppend {
			from = resume.Offset
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		data, oldest, end, ok, err := backend.Snapshot(ctx, from, wantAppend, limit)
		cancel()
		if err != nil {
			return OutputPage{}, err
		}
		reset := false
		start := oldest
		if resume != nil {
			reset = !wantAppend || !ok
			if !reset {
				start = resume.Offset
			}
		}
		if wantAppend && !ok {
			ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
			data, oldest, end, _, err = backend.Snapshot(ctx2, 0, false, limit)
			cancel2()
			if err != nil {
				return OutputPage{}, err
			}
			start = oldest
		}
		if len(data) > limit {
			data = data[:limit]
		}
		n := uint64(len(data))
		return OutputPage{
			Generation: gen, Start: start, End: end, NextOffset: start + n,
			Data: data, Reset: reset, HistoryTruncated: oldest > 0, Limited: start+n < end,
		}, nil
	}
	ring := r.ring
	s.mu.Unlock()

	oldest, end := ring.Range()
	start := oldest
	reset := false
	if resume != nil {
		reset = resume.Generation != gen || resume.Offset < oldest || resume.Offset > end
		if !reset {
			start = resume.Offset
		}
	}
	data, oldest, end, ok := ring.Slice(start, limit)
	if !ok {
		// Ring advanced between Range and Slice: fall back to oldest retained byte.
		data, oldest, end, _ = ring.Slice(oldest, limit)
		start = oldest
		if resume != nil {
			reset = true
		}
	}
	n := uint64(len(data))
	return OutputPage{
		Generation: gen, Start: start, End: end, NextOffset: start + n,
		Data: data, Reset: reset, HistoryTruncated: oldest > 0, Limited: start+n < end,
	}, nil
}
