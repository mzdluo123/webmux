package hybrid

import (
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/statefile"
)

// recoverAfterRestart marks active records for recovery when opened.
// Leftover processes matching the recorded root identity, session ID marker,
// or descendant tree are terminated before active records become interrupted.
func (r *records) recoverAfterRestart(now time.Time) error {
	return r.recoverAfterRestartWithSkip(now, nil)
}

// recoverAfterRestartWithSkip runs restart recovery while skipping any record
// ID currently owned by a live reattached session.
func (r *records) recoverAfterRestartWithSkip(now time.Time, skip func(id string) bool) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.mu.Lock()
	if err := r.unavailableLocked(); err != nil {
		r.mu.Unlock()
		return err
	}
	baseRev := r.rev
	next := slices.Clone(r.list)
	r.mu.Unlock()
	changedIDs := map[string]struct{}{}
	for i, rec := range next {
		if skip != nil && skip(rec.ID) {
			continue
		}
		if rec.State != StateActive && rec.PID == 0 && rec.Process == nil {
			continue
		}
		cleaned := cleanupRecordOrphans(rec.ID, rec.PID, rec.Process)
		rec = rec.clone()
		recChanged := false
		if cleaned && (rec.PID != 0 || rec.Process != nil) {
			rec.PID, rec.Process = 0, nil
			recChanged = true
		}
		if rec.State == StateActive {
			at := now.UTC()
			rec.State, rec.InterruptedAt, rec.UpdatedAt = StateInterrupted, &at, at
			if rec.Activity == "" {
				rec.Activity = "idle"
			}
			rec.ResumeOnOpen = true
			recChanged = true
		}
		if recChanged {
			next[i] = rec
			changedIDs[rec.ID] = struct{}{}
		}
	}
	if len(changedIDs) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.commitMutationFromRevLocked(baseRev, next, func() {
		r.applyRecoveryLocked(next, changedIDs)
	})
}

// close writes any pending change and releases the file lock.
func (r *records) close() {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.stopPendingLocked()
	// Mark closed before releasing mu for the final flush so no concurrent
	// coalesced update can slip in after the final snapshot is captured.
	r.closed = true
	if r.dirty && r.broken == nil {
		snapshot := cloneRecordSlice(r.list)
		if err := r.commitSnapshotLocked(snapshot, r.rev); err != nil {
			r.log.Error("hybrid records final write failed; changes are not persisted", "error", err)
		}
	}
	r.mu.Unlock()
	r.store.Close()
}

// markReleased sets rel on every record in ids and writes the file at once.
// Every record must exist and be closed or interrupted; otherwise nothing
// changes.
func (r *records) markReleased(ids []string, rel Release) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.unavailableLocked(); err != nil {
		return err
	}
	next := slices.Clone(r.list)
	for _, id := range ids {
		i := r.index(id)
		if i < 0 {
			return fmt.Errorf("%w: 记录 %s", ErrNotFound, id)
		}
		if next[i].State == StateActive {
			return fmt.Errorf("%w: 会话 %s 仍在运行", ErrConflict, id)
		}
		rec := next[i].clone()
		at := rel
		rec.Released = &at
		rec.ResumeOnOpen = false
		next[i] = rec
	}
	return r.commitMutationLocked(next, func() {
		for _, id := range ids {
			if idx := r.index(id); idx >= 0 {
				rec := r.list[idx].clone()
				at := rel
				rec.Released = &at
				rec.ResumeOnOpen = false
				r.list[idx] = rec
			}
		}
	})
}

// clearReleased removes the release mark releaseID from every record that
// carries it, writes the file at once and returns their IDs.
func (r *records) clearReleased(releaseID string) ([]string, error) {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.unavailableLocked(); err != nil {
		return nil, err
	}
	next := slices.Clone(r.list)
	var ids []string
	for i, rec := range next {
		if rec.Released == nil || rec.Released.ID != releaseID {
			continue
		}
		rec = rec.clone()
		rec.Released = nil
		next[i] = rec
		ids = append(ids, rec.ID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err := r.commitMutationLocked(next, func() {
		for i, rec := range r.list {
			if rec.Released == nil || rec.Released.ID != releaseID {
				continue
			}
			rec = rec.clone()
			rec.Released = nil
			r.list[i] = rec
		}
	}); err != nil {
		return nil, err
	}
	return ids, nil
}

// retryable reports whether a failed write may succeed later: an I/O or
// permission failure can pass, an oversize or frozen store cannot.
func retryable(err error) bool {
	return statefile.IsKind(err, statefile.IO) || statefile.IsKind(err, statefile.Permission)
}

// setLogger sets where failed coalesced writes are reported.
func (r *records) setLogger(log *slog.Logger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log = log
}

func (r *records) stopPendingLocked() {
	if r.pending != nil {
		r.pending.Stop()
		r.pending = nil
	}
	r.pendingGen++
}

func (r *records) scheduleLocked() {
	r.scheduleAfterLocked(persistDelay)
}

func (r *records) scheduleAfterLocked(delay time.Duration) {
	if r.closed || r.pending != nil || !r.dirty {
		return
	}
	r.pendingGen++
	gen := r.pendingGen
	r.pending = time.AfterFunc(delay, func() {
		r.writeMu.Lock()
		defer r.writeMu.Unlock()
		r.mu.Lock()
		defer r.mu.Unlock()
		if gen != r.pendingGen {
			return
		}
		r.pending = nil
		if r.unavailableLocked() != nil || !r.dirty {
			return
		}
		snapshot := cloneRecordSlice(r.list)
		if err := r.commitSnapshotLocked(snapshot, r.rev); err != nil {
			// Memory is now ahead of the disk. Say so, and keep trying while
			// the failure can pass (a full disk); an uncertain commit
			// already froze the store inside statefile.
			r.log.Error("hybrid records write failed; changes are not persisted", "error", err)
		}
	})
}

// commitLocked writes list to disk for seedRecords tests; mu is released
// during filesystem I/O and held on return.
func (r *records) commitLocked(list []Record) error {
	return r.commitSnapshotLocked(list, r.rev)
}

// commitSnapshotLocked persists a point-in-time snapshot captured at
// targetRev. writeMu excludes concurrent commits; mu is released during I/O
// so readers and coalesced updates never wait on fsync.
func (r *records) commitSnapshotLocked(snapshot []Record, targetRev uint64) error {
	r.stopPendingLocked()
	r.mu.Unlock()
	err := r.commitStore(storedRecords{V: recordsVersion, Records: snapshot})
	r.mu.Lock()
	if err != nil {
		r.dirty = r.rev > r.persistedRev
		if r.dirty && retryable(err) {
			r.scheduleAfterLocked(retryDelay)
		}
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if targetRev > r.persistedRev {
		r.persistedRev = targetRev
	}
	r.dirty = r.rev > r.persistedRev
	if r.dirty {
		r.scheduleLocked()
	}
	return nil
}

// commitMutationLocked persists a durable mutation snapshot computed from the
// current r.rev.
func (r *records) commitMutationLocked(snapshot []Record, apply func()) error {
	return r.commitMutationFromRevLocked(r.rev, snapshot, apply)
}

// commitMutationFromRevLocked persists a durable mutation snapshot while
// allowing concurrent coalesced updates under mu. When no coalesced update
// occurred since baseRev, snapshot becomes r.list directly; otherwise apply
// replays only the durable delta onto the latest r.list and keeps coalesced
// updates dirty so the timer flushes the merged state.
func (r *records) commitMutationFromRevLocked(baseRev uint64, snapshot []Record, apply func()) error {
	r.stopPendingLocked()
	r.mu.Unlock()
	err := r.commitStore(storedRecords{V: recordsVersion, Records: snapshot})
	r.mu.Lock()
	if err != nil {
		r.dirty = r.rev > r.persistedRev
		if r.dirty {
			switch {
			case retryable(err):
				r.scheduleAfterLocked(retryDelay)
			case !statefile.IsKind(err, statefile.CommitUncertain) && !statefile.IsKind(err, statefile.Closed):
				// A speculative immediate mutation was rejected (e.g. TooLarge),
				// while previously accepted coalesced updates in r.list remain valid.
				r.scheduleAfterLocked(persistDelay)
			}
		}
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if r.rev == baseRev {
		r.list = snapshot
		r.rev++
		r.persistedRev = r.rev
		r.dirty = false
		return nil
	}
	apply()
	r.rev++
	if baseRev > r.persistedRev {
		r.persistedRev = baseRev
	}
	r.dirty = true
	r.scheduleLocked()
	return nil
}

func (r *records) applyAddLocked(rec Record, evicted []Record) {
	if len(evicted) > 0 {
		drop := make(map[string]struct{}, len(evicted))
		for _, ev := range evicted {
			drop[ev.ID] = struct{}{}
		}
		r.list = slices.DeleteFunc(r.list, func(item Record) bool {
			_, ok := drop[item.ID]
			return ok
		})
	}
	if r.index(rec.ID) < 0 {
		r.list = append(r.list, rec.clone())
	}
}

func (r *records) applyRecoveryLocked(recovered []Record, changedIDs map[string]struct{}) {
	byID := make(map[string]Record, len(changedIDs))
	for _, rec := range recovered {
		if _, ok := changedIDs[rec.ID]; ok {
			byID[rec.ID] = rec
		}
	}
	for i, cur := range r.list {
		rec, ok := byID[cur.ID]
		if !ok {
			continue
		}
		updated := cur.clone()
		updated.PID = rec.PID
		updated.Process = rec.Process
		updated.State = rec.State
		updated.InterruptedAt = rec.InterruptedAt
		updated.UpdatedAt = rec.UpdatedAt
		updated.Activity = rec.Activity
		updated.ResumeOnOpen = rec.ResumeOnOpen
		r.list[i] = updated
	}
}

func cloneRecordSlice(list []Record) []Record {
	out := make([]Record, len(list))
	for i, rec := range list {
		out[i] = rec.clone()
	}
	return out
}
