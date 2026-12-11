package session

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/procpeek"
)

func (m *Manager) Subscribe() *ListSubscriber {
	m.mu.Lock()
	defer m.mu.Unlock()
	sub := &ListSubscriber{Out: make(chan Event, sessionListQueueCapacity), Slow: make(chan struct{})}
	sub.Out <- Event{Type: "snapshot", Sessions: m.listLocked()}
	m.subs[sub] = struct{}{}
	return sub
}
func (m *Manager) Unsubscribe(sub *ListSubscriber) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.subs, sub)
}

// Observe registers a cache-only observer and captures its initial snapshot
// under the same lock. Publication calls observers without a session lock.
func (m *Manager) Observe(observer ListObserver) func() {
	m.mu.Lock()
	if m.observers == nil {
		m.observers = make(map[ListObserver]struct{})
	}
	m.observers[observer] = struct{}{}
	observer.Observe(Event{Type: "snapshot", Sessions: m.listLocked()})
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		delete(m.observers, observer)
		m.mu.Unlock()
	}
}

// NotifyRemoved invalidates a session's canonical record after its durable
// removal, even when its runtime was already removed. It does not close a
// runtime or replace Remove's earlier lifecycle notification.
func (m *Manager) NotifyRemoved(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.publishLocked(Event{Type: "removed", ID: id})
}
func (m *Manager) publishLocked(e Event) {
	for observer := range m.observers {
		observer.Observe(e)
	}
	for sub := range m.subs {
		if sub.failed {
			continue
		}
		select {
		case sub.Out <- e:
		default:
			sub.failed = true
			close(sub.Slow)
		}
	}
}
func (m *Manager) updates() {
	defer close(m.updatesDone)
	timer := time.NewTicker(500 * time.Millisecond)
	defer timer.Stop()
	previous := make(map[string]Info)
	previewSent := make(map[string]time.Time)
	var snapshot procpeek.Snapshot
	probeTick := false
	for {
		select {
		case <-m.done:
			return
		case now := <-timer.C:
			probeTick = !probeTick
			m.mu.Lock()
			list := make([]*Session, 0, len(m.sessions))
			for _, s := range m.sessions {
				list = append(list, s)
			}
			m.mu.Unlock()
			if probeTick {
				table := procpeek.Processes()
				reapAdopted(table)
				if len(list) > 0 {
					snapshot = procpeek.NewSnapshot(table)
				}
			}
			if len(list) == 0 && len(previous) == 0 {
				continue
			}
			// Classify every 500 ms using the once-per-second process table.
			// This leaves headroom for delivering the 3-second waiting signal.
			// Classification reads /proc, so it runs without the manager lock.
			infos := make(map[*Session]Info, len(list))
			for _, s := range list {
				infos[s] = s.evaluate(now, snapshot, m.options.IdleAfter, m.patterns)
			}
			m.mu.Lock()
			for id, s := range m.sessions {
				info, evaluated := infos[s]
				if !evaluated {
					// Created after classification; the next tick covers it.
					continue
				}
				old, known := previous[id]
				if known && now.Sub(previewSent[id]) < 2*time.Second {
					info.Preview = old.Preview
				}
				if !known || !sameDisplay(old, info) {
					m.publishLocked(Event{Type: "updated", Session: &info})
					s.publishState()
					if !known || old.Preview != info.Preview {
						previewSent[id] = now
					}
					previous[id] = info
				}
			}
			for id := range previous {
				if _, exists := m.sessions[id]; !exists {
					delete(previous, id)
					delete(previewSent, id)
				}
			}
			m.mu.Unlock()
		}
	}
}

// ShutdownOptions controls whether Shutdown preserves Sidecar PTY sessions
// (default when called by serve on SIGTERM/restart) or terminates them all.
type ShutdownOptions struct {
	KillSessions bool
}

// MarkDetaching marks every Sidecar session as detaching before HTTP/WS
// contexts are cancelled, so WebSocket Session.Detach callbacks do not erase
// the persisted controller recorded in ptyd.
func (m *Manager) MarkDetaching() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	for _, s := range list {
		s.mu.Lock()
		if s.run != nil && s.run.backend != nil {
			s.run.detaching = true
			if s.sideSyncTimer != nil {
				s.sideSyncTimer.Stop()
				s.sideSyncTimer = nil
			}
		}
		s.mu.Unlock()
	}
}

// PreservedSidecarCount returns the number of live (non-exited) sessions
// currently hosted by external ptyd Sidecars.
func (m *Manager) PreservedSidecarCount() int {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	count := 0
	for _, s := range list {
		s.mu.Lock()
		if s.run != nil && s.run.backend != nil && s.info.ExitCode == nil {
			count++
		}
		s.mu.Unlock()
	}
	return count
}

func (m *Manager) Shutdown(ctx context.Context) {
	m.ShutdownWithOptions(ctx, ShutdownOptions{KillSessions: true})
}

// DetachSidecars sends final metadata and FrameDetach to every Sidecar session
// while leaving non-sidecar sessions (such as hybrid shells) untouched so
// feature services like chat can shut down cleanly before ShutdownWithOptions
// closes them.
func (m *Manager) DetachSidecars(ctx context.Context) {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	m.detachSidecarSessions(ctx, list)
}

func (m *Manager) detachSidecarSessions(ctx context.Context, list []*Session) {
	detachCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var detachedRuns []*run
	for _, s := range list {
		s.mu.Lock()
		r := s.run
		isSidecar := r != nil && r.backend != nil
		if !isSidecar || r.detached {
			s.mu.Unlock()
			continue
		}
		r.detaching = true
		r.detached = true
		s.cancelControlGraceLocked()
		if s.sideSyncTimer != nil {
			s.sideSyncTimer.Stop()
			s.sideSyncTimer = nil
		}
		backend := r.backend
		finalPatch := s.finalSidePatchLocked()
		s.mu.Unlock()
		detachedRuns = append(detachedRuns, r)
		wg.Add(1)
		go func(b runBackend, patch any) {
			defer wg.Done()
			if patch != nil {
				b.SyncMeta(patch)
			}
			_ = b.Detach(detachCtx)
		}(backend, finalPatch)
	}
	wg.Wait()
	for _, r := range detachedRuns {
		select {
		case <-r.done:
		case <-detachCtx.Done():
		}
	}
}

func (m *Manager) ShutdownWithOptions(ctx context.Context, opts ShutdownOptions) {
	m.mu.Lock()
	m.stopped = true
	m.mu.Unlock()
	// Wait for an in-flight create to either register or clean up its process
	// before taking the list Shutdown will close or detach.
	m.createMu.Lock()
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	m.createMu.Unlock()

	if !opts.KillSessions {
		m.detachSidecarSessions(ctx, list)
		for _, s := range list {
			s.mu.Lock()
			isSidecar := s.run != nil && s.run.backend != nil
			s.mu.Unlock()
			if isSidecar {
				continue
			}
			// Non-sidecar sessions (e.g. hybrid shells, inproc) stop normally.
			s.Close()
		}
		for _, s := range list {
			s.mu.Lock()
			isSidecar := s.run != nil && s.run.backend != nil
			s.mu.Unlock()
			if isSidecar {
				continue
			}
			s.awaitProcesses(ctx)
			if s.shell {
				s.retire(true)
			}
		}
		reapAdopted(procpeek.Processes())
		m.stopOnce.Do(func() { close(m.done) })
		<-m.updatesDone
		return
	}

	// KillSessions=true: close and await all sessions in parallel so every
	// Sidecar shares the 10-second shutdown budget.
	for _, s := range list {
		s.Close()
	}
	var wg sync.WaitGroup
	for _, s := range list {
		wg.Add(1)
		go func(sess *Session) {
			defer wg.Done()
			sess.awaitProcesses(ctx)
			sess.mu.Lock()
			var backend runBackend
			if sess.run != nil {
				backend = sess.run.backend
			}
			sess.mu.Unlock()
			if backend != nil {
				_ = backend.Remove(ctx)
			}
			if sess.shell {
				sess.retire(true)
			}
		}(s)
	}
	wg.Wait()
	reapAdopted(procpeek.Processes())
	m.stopOnce.Do(func() { close(m.done) })
	<-m.updatesDone
}

// Notify publishes a feature's already-committed metadata change through the
// same bounded, ordered source as process updates. It performs no feature I/O.
func (m *Manager) Notify(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return
	}
	s.mu.Lock()
	info := s.infoLocked()
	s.broadcastLocked(Message{Info: &info})
	s.scheduleSideSyncLocked(false)
	s.mu.Unlock()
	m.publishLocked(Event{Type: "updated", Session: &info})
}

// MaxNameBytes bounds a user-chosen session name, the same limit an OSC title
// is held to.
const MaxNameBytes = 512

// Rename gives session id the user-chosen name, which then outranks terminal
// and agent titles. An empty name hands the title back to them, showing the
// launch directory until one arrives. A name is trimmed and may not hold
// control characters or exceed MaxNameBytes.
func (m *Manager) Rename(id, name string) (Info, error) {
	name = strings.TrimSpace(name)
	if len(name) > MaxNameBytes || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return Info{}, fmt.Errorf("%w: 名称不能含控制字符或超过 %d 字节", ErrInvalid, MaxNameBytes)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Info{}, ErrNotFound
	}
	s.mu.Lock()
	s.userTitle = name
	s.info.Title = filepath.Base(s.info.Cwd)
	s.info.PlaceholderTitle = name == ""
	if name != "" {
		s.info.Title = name
	}
	info := s.infoLocked()
	s.broadcastLocked(Message{Info: &info})
	s.scheduleSideSyncLocked(false)
	s.mu.Unlock()
	m.publishLocked(Event{Type: "updated", Session: &info})
	return info, nil
}

// SetUnread updates session id's read/unread state and broadcasts any change
// to list and terminal subscribers.
func (m *Manager) SetUnread(id string, unread bool) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Info{}, ErrNotFound
	}
	s.mu.Lock()
	changed := s.info.Unread != unread
	s.info.Unread = unread
	info := s.infoLocked()
	if changed {
		s.broadcastLocked(Message{Info: &info})
		s.scheduleSideSyncLocked(false)
	}
	s.mu.Unlock()
	if changed {
		m.publishLocked(Event{Type: "updated", Session: &info})
	}
	return info, nil
}
