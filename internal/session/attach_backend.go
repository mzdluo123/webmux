package session

import (
	"context"
	"time"
)

func (s *Session) releaseAttachTail(r *run) {
	if r.attachingCount.Add(-1) == 0 {
		s.mu.Lock()
		if r.attachingCount.Load() == 0 {
			r.clearRecentLocked()
		}
		s.mu.Unlock()
	}
}

func (s *Session) attachBackendClient(o AttachOptions, r *run, backend runBackend, gen string, alreadyTruncated bool) (*Subscriber, error) {
	defer s.releaseAttachTail(r)
	wantAppend := o.Resume != nil && o.Resume.Generation == gen
	from := uint64(0)
	if wantAppend {
		from = o.Resume.Offset
	}
	var (
		snapData           []byte
		snapStart, snapEnd uint64
		skipSnapshot       = !wantAppend && alreadyTruncated
	)
	if !skipSnapshot {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var snapOK bool
		var err error
		snapData, snapStart, snapEnd, snapOK, err = backend.Snapshot(ctx, from, wantAppend, 0)
		cancel()
		if err != nil {
			return nil, err
		}
		if wantAppend && !snapOK {
			wantAppend = false
			if snapStart > 0 {
				skipSnapshot = true
			} else {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
				snapData, snapStart, snapEnd, _, err = backend.Snapshot(ctx2, 0, false, 0)
				cancel2()
				if err != nil {
					return nil, err
				}
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != r {
		return nil, ErrNoRun
	}
	if o.Client == "" {
		o.Client = randomClientID()
	}
	s.nextSeq++
	sub := &Subscriber{Out: make(chan Message, terminalOutputQueueCapacity), Slow: make(chan struct{}), client: o.Client, label: o.Label, seq: s.nextSeq}
	if s.control == nil {
		s.setControlLocked(sub)
	} else if s.control.ClientID == sub.client {
		// A reconnect supersedes the connection it replaces.
		s.cancelControlGraceLocked()
		s.controlSub = sub
		if s.control.Label != sub.label {
			s.control.Label = sub.label
			s.broadcastLocked(s.controlLocked())
		}
	}
	firstAttach := !s.run.attached
	s.run.attached = true
	s.subs[sub] = struct{}{}
	s.subCount.Store(int32(len(s.subs)))
	s.scheduleSideSyncLocked(firstAttach)

	s.sendLocked(sub, s.controlLocked())
	if skipSnapshot {
		end := max(snapEnd, r.ringEnd)
		sub.skipUntil = end
		position := Position{Generation: s.info.Generation, Mode: "reset", Start: end, End: end, Truncated: true}
		s.sendLocked(sub, positionMessage(position))
		s.sendLocked(sub, frameMessage(s.preview.RecoveryFrame()))
		s.sendLocked(sub, s.stateLocked())
		if s.info.ExitCode != nil {
			s.sendLocked(sub, exitMessage(*s.info.ExitCode))
		}
		s.repaintLocked()
		return sub, nil
	}

	// Stitch any live bytes that arrived while Session.mu was released.
	tail, tailOK := r.tailAfterLocked(snapEnd)
	if !tailOK {
		end := max(snapEnd, r.ringEnd)
		sub.skipUntil = end
		position := Position{Generation: s.info.Generation, Mode: "reset", Start: end, End: end, Truncated: true}
		s.sendLocked(sub, positionMessage(position))
		s.sendLocked(sub, frameMessage(s.preview.RecoveryFrame()))
		s.sendLocked(sub, s.stateLocked())
		if s.info.ExitCode != nil {
			s.sendLocked(sub, exitMessage(*s.info.ExitCode))
		}
		s.repaintLocked()
		return sub, nil
	}
	combinedEnd := snapEnd + uint64(len(tail))
	sub.skipUntil = combinedEnd
	position := Position{Generation: s.info.Generation, Mode: "reset", Start: snapStart, End: combinedEnd, Truncated: snapStart > 0}
	if wantAppend {
		position.Mode, position.Start = "append", o.Resume.Offset
		s.sendLocked(sub, positionMessage(position))
		if len(snapData)+len(tail) > 0 {
			frame := make([]byte, 1+len(snapData)+len(tail))
			frame[0] = 0
			copy(frame[1:], snapData)
			copy(frame[1+len(snapData):], tail)
			s.sendLocked(sub, frameMessage(frame))
		}
	} else if position.Truncated {
		position.Start = combinedEnd
		s.sendLocked(sub, positionMessage(position))
		s.sendLocked(sub, frameMessage(s.preview.RecoveryFrame()))
	} else {
		s.sendLocked(sub, positionMessage(position))
		frame := make([]byte, 1+len(snapData)+len(tail))
		frame[0] = 1
		copy(frame[1:], snapData)
		copy(frame[1+len(snapData):], tail)
		s.sendLocked(sub, frameMessage(frame))
	}
	s.sendLocked(sub, s.stateLocked())
	if s.info.ExitCode != nil {
		s.sendLocked(sub, exitMessage(*s.info.ExitCode))
	}
	if position.Mode == "reset" && position.Truncated {
		s.repaintLocked()
	}
	return sub, nil
}

func (s *Session) replayBackendClient(sub *Subscriber, r *run, backend runBackend, alreadyTruncated bool) {
	defer s.releaseAttachTail(r)
	var (
		snapData           []byte
		snapStart, snapEnd uint64
	)
	if !alreadyTruncated {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var err error
		snapData, snapStart, snapEnd, _, err = backend.Snapshot(ctx, 0, false, 0)
		cancel()
		if err != nil {
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != r {
		return
	}
	if _, ok := s.subs[sub]; !ok {
		return
	}
	var statuses []Message
	for {
		select {
		case m := <-sub.Out:
			sub.Release(m)
			if m.Submission != nil {
				statuses = append(statuses, m)
			}
		default:
			tail, tailOK := r.tailAfterLocked(snapEnd)
			truncated := alreadyTruncated || snapStart > 0 || !tailOK
			combinedEnd := snapEnd + uint64(len(tail))
			if truncated {
				combinedEnd = max(combinedEnd, r.ringEnd)
			}
			sub.skipUntil = combinedEnd
			s.sendLocked(sub, s.controlLocked())
			position := Position{Generation: s.info.Generation, Mode: "reset", Start: snapStart, End: combinedEnd, Truncated: truncated}
			if truncated {
				position.Start = combinedEnd
				s.sendLocked(sub, positionMessage(position))
				s.sendLocked(sub, frameMessage(s.preview.RecoveryFrame()))
			} else {
				s.sendLocked(sub, positionMessage(position))
				frame := make([]byte, 1+len(snapData)+len(tail))
				frame[0] = 1
				copy(frame[1:], snapData)
				copy(frame[1+len(snapData):], tail)
				s.sendLocked(sub, frameMessage(frame))
			}
			s.sendLocked(sub, s.stateLocked())
			for _, m := range statuses {
				s.sendLocked(sub, m)
			}
			if s.info.ExitCode != nil {
				s.sendLocked(sub, exitMessage(*s.info.ExitCode))
			}
			if truncated {
				s.repaintLocked()
			}
			return
		}
	}
}
