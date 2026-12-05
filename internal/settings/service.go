package settings

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/statefile"
)

type Service struct {
	mu          sync.Mutex
	store       *statefile.Handle[storedFile]
	current     Snapshot
	broken      error
	subscribers map[*Subscription]bool
	commit      func(storedFile) error
}

// A closed queue means reconnect for a fresh snapshot. No publisher blocks.
type Subscription struct {
	Events  <-chan Event
	queue   chan Event
	service *Service
}

func Open(dir string) *Service {
	s := &Service{subscribers: map[*Subscription]bool{}}
	var f storedFile
	var err error
	s.store, f, err = statefile.Open[storedFile](dir, statefile.Settings, validate)
	if err != nil && !statefile.IsKind(err, statefile.Missing) {
		s.broken = err
	} else if err == nil {
		s.current = f.Snapshot
		s.current.Values.LegacyTheme = nil
		s.current.Values.LegacyFontSize = nil
		s.current.Values.LegacyChatIdleSleepMinutes = nil
		s.current.Values.LegacyArtifactPrompt = nil
		s.current.Values.LegacyForceSoftKeys = nil
		s.current.Values.QuickCommands = nameLegacyCommands(s.current.Values.QuickCommands)
	}
	s.commit = s.store.Commit
	return s
}

// SetWorktreeCloneDefault supplies the generated preference before serving clients.
func (s *Service) SetWorktreeCloneDefault(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.Values.WorktreeClone == "" {
		switch mode {
		case "enabled", "unsupported", "unknown", "disabled":
			s.current.Values.WorktreeClone = mode
		}
	}
}
func (s *Service) unavailable() error {
	if s.broken == nil {
		s.broken = s.store.Err()
	}
	if s.broken != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, s.broken)
	}
	return nil
}
func (s *Service) Snapshot() (Snapshot, error) {
	if s == nil {
		return Snapshot{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.unavailable(); err != nil {
		return Snapshot{}, err
	}
	return clone(s.current), nil
}
func (s *Service) Patch(base int64, changes Changes) (Snapshot, error) {
	return s.patch(base, changes, nil)
}

// PatchWithSessionPinFilter validates the patch and prunes expired pins
// before committing the same revision. keep reads in-memory metadata only.
func (s *Service) PatchWithSessionPinFilter(base int64, changes Changes, keep func(string) bool) (Snapshot, error) {
	return s.patch(base, changes, keep)
}

func (s *Service) patch(base int64, changes Changes, keep func(string) bool) (Snapshot, error) {
	if s == nil {
		return Snapshot{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.unavailable(); err != nil {
		return Snapshot{}, err
	}
	if base != s.current.Revision {
		return Snapshot{}, ErrConflict
	}
	return s.patchLocked(changes, keep)
}

// PruneSessionPins publishes the updated order only when stale IDs are found.
func (s *Service) PruneSessionPins(keep func(string) bool) (Snapshot, error) {
	if s == nil {
		return Snapshot{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.unavailable(); err != nil {
		return Snapshot{}, err
	}
	pins := retainSessionPins(s.current.Values.SessionPins, keep)
	if len(pins) == len(s.current.Values.SessionPins) {
		return clone(s.current), nil
	}
	return s.patchLocked(Changes{Fields: map[string]bool{"sessionPins": true}, Values: Values{SessionPins: pins}}, nil)
}

// PinHomeWorktrees adds newly discovered linked worktree IDs to repoID's home
// page display list and publishes the change when new entries fit within the
// settings bounds. When repoID has no explicit entry yet, mainWorktreeID seeds
// the default main worktree before appending added IDs.
func (s *Service) PinHomeWorktrees(repoID, mainWorktreeID string, added []string) error {
	if s == nil {
		return ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.unavailable(); err != nil {
		return err
	}
	if repoID == "" || !validText(repoID, 128) || len(added) == 0 {
		return nil
	}
	nextHome := make(map[string][]string, len(s.current.Values.HomeWorktrees)+1)
	total := 0
	for k, list := range s.current.Values.HomeWorktrees {
		copied := append([]string{}, list...)
		nextHome[k] = copied
		total += len(copied)
	}
	existing, hasRepo := nextHome[repoID]
	if !hasRepo && len(nextHome) >= 200 {
		return nil
	}
	list := append([]string{}, existing...)
	seen := make(map[string]bool, len(list)+len(added)+1)
	for _, wid := range list {
		seen[wid] = true
	}
	if !hasRepo && mainWorktreeID != "" && validText(mainWorktreeID, 128) && !seen[mainWorktreeID] && total < 2000 {
		list = append(list, mainWorktreeID)
		seen[mainWorktreeID] = true
		total++
	}
	appended := false
	for _, wid := range added {
		if wid == "" || !validText(wid, 128) || seen[wid] {
			continue
		}
		if len(list) >= 1000 || total >= 2000 {
			break
		}
		list = append(list, wid)
		seen[wid] = true
		total++
		appended = true
	}
	if !appended {
		return nil
	}
	nextHome[repoID] = list
	_, err := s.patchLocked(Changes{Fields: map[string]bool{"homeWorktrees": true}, Values: Values{HomeWorktrees: nextHome}}, nil)
	return err
}

// RetainWorktreePins removes worktree IDs absent from liveIDs in repoID's
// worktreePins entry and publishes a revision only when stale IDs are dropped.
func (s *Service) RetainWorktreePins(repoID string, liveIDs []string) error {
	if s == nil {
		return ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.unavailable(); err != nil {
		return err
	}
	existing := s.current.Values.WorktreePins[repoID]
	if len(existing) == 0 {
		return nil
	}
	live := make(map[string]bool, len(liveIDs))
	for _, id := range liveIDs {
		live[id] = true
	}
	kept := make([]string, 0, len(existing))
	for _, id := range existing {
		if live[id] {
			kept = append(kept, id)
		}
	}
	if len(kept) == len(existing) {
		return nil
	}
	next := cloneStringSliceMap(s.current.Values.WorktreePins)
	if len(kept) > 0 {
		next[repoID] = kept
	} else {
		delete(next, repoID)
	}
	_, err := s.patchLocked(Changes{Fields: map[string]bool{"worktreePins": true}, Values: Values{WorktreePins: next}}, nil)
	return err
}

// DropRepositoryWorktreePins deletes repoID's worktreePins entry when present.
func (s *Service) DropRepositoryWorktreePins(repoID string) error {
	return s.RetainWorktreePins(repoID, nil)
}

func retainSessionPins(pins []string, keep func(string) bool) []string {
	return slices.DeleteFunc(slices.Clone(pins), func(id string) bool { return !keep(id) })
}

func (s *Service) patchLocked(changes Changes, keep func(string) bool) (Snapshot, error) {
	base := s.current.Revision
	if base >= 9007199254740991 {
		return Snapshot{}, ErrInvalid
	}
	values, err := apply(s.current.Values, changes)
	if err != nil {
		return Snapshot{}, err
	}
	if keep != nil && changes.Fields["sessionPins"] {
		values.SessionPins = retainSessionPins(values.SessionPins, keep)
	}
	next := Snapshot{Revision: base + 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano), Values: values}
	if err = s.commit(storedFile{V: 1, Snapshot: next}); err != nil {
		s.broken = err
		for sub := range s.subscribers {
			close(sub.queue)
			delete(s.subscribers, sub)
		}
		return Snapshot{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	s.current = next
	for sub := range s.subscribers {
		fields := map[string]bool{}
		for k := range changes.Fields {
			fields[k] = true
		}
		event := Event{Revision: next.Revision, UpdatedAt: next.UpdatedAt, Changes: Changes{Fields: fields, Values: cloneValues(next.Values)}}
		select {
		case sub.queue <- event:
		default:
			close(sub.queue)
			delete(s.subscribers, sub)
		}
	}
	return clone(next), nil
}
func (s *Service) Subscribe() (*Subscription, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.unavailable(); err != nil {
		return nil, err
	}
	q := make(chan Event, 16)
	sub := &Subscription{Events: q, queue: q, service: s}
	snapshot := clone(s.current)
	q <- Event{Snapshot: &snapshot}
	s.subscribers[sub] = true
	return sub, nil
}
func (sub *Subscription) Close() {
	s := sub.service
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribers[sub] {
		delete(s.subscribers, sub)
		close(sub.queue)
	}
}
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store.Close()
	for sub := range s.subscribers {
		close(sub.queue)
		delete(s.subscribers, sub)
	}
}

// Inspect is read-only, including when the document is missing or corrupt.
func Inspect(dir string) (Snapshot, error) {
	f, err := statefile.ReadSnapshot[storedFile](dir, statefile.Settings, validate)
	return f.Snapshot, err
}
