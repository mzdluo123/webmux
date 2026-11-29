//go:build linux || darwin

package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/attentionkind"
)

func TestSessionUnreadLifecycleAndToggle(t *testing.T) {
	m := relationsManager(t, Options{})
	s, err := m.Create(CreateInput{Cmd: []string{"/bin/sh", "-c", "sleep 30"}})
	if err != nil {
		t.Fatal(err)
	}
	id := s.Info().ID
	if s.Info().Unread {
		t.Fatal("new session started unread")
	}

	sub := m.Subscribe()
	defer m.Unsubscribe(sub)

	// Manual mark unread broadcasts updated event.
	info, err := m.SetUnread(id, true)
	if err != nil || !info.Unread {
		t.Fatalf("SetUnread(true): %+v %v", info.Unread, err)
	}
	waitEvent(t, sub, func(e Event) bool {
		return e.Type == "updated" && e.Session != nil && e.Session.ID == id && e.Session.Unread
	})

	// Manual mark read clears unread and broadcasts.
	info, err = m.SetUnread(id, false)
	if err != nil || info.Unread {
		t.Fatalf("SetUnread(false): %+v %v", info.Unread, err)
	}
	waitEvent(t, sub, func(e Event) bool {
		return e.Type == "updated" && e.Session != nil && e.Session.ID == id && !e.Session.Unread
	})

	// Missing session returns ErrNotFound.
	if _, err := m.SetUnread("missing1", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetUnread missing: %v, want ErrNotFound", err)
	}

	// Raising CLI attention marks unread; user input clears it.
	if info, err := m.RaiseAttention(id, attentionkind.Done, "finished"); err != nil || !info.Unread {
		t.Fatalf("RaiseAttention: unread=%v err=%v", info.Unread, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.WriteContext(ctx, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if s.Info().Unread {
		t.Fatal("user input did not clear unread")
	}

	// OSC 7501 program attention marks unread.
	s.mu.Lock()
	s.programStatusLocked("blocked", "permission", time.Now())
	s.mu.Unlock()
	if !s.Info().Unread {
		t.Fatal("programStatus blocked did not mark unread")
	}
}

func TestSessionUnreadOnNaturalExitVsClose(t *testing.T) {
	m := relationsManager(t, Options{})

	// Natural exit marks unread.
	natural, err := m.Create(CreateInput{Cmd: []string{"/bin/sh", "-c", "exit 0"}})
	if err != nil {
		t.Fatal(err)
	}
	<-natural.Done()
	if !natural.Info().Unread {
		t.Fatal("natural exit did not mark session unread")
	}

	// Explicit Close does not mark unread.
	closed, err := m.Create(CreateInput{Cmd: []string{"/bin/sh", "-c", "sleep 30"}})
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	<-closed.Done()
	if closed.Info().Unread {
		t.Fatal("explicit Close marked session unread")
	}
}

func TestSessionUnreadOnChatOverlayAttention(t *testing.T) {
	t.Parallel()
	m := shellManager(t)
	s := createShell(t, m, newFakeDriver())
	if s.Info().Unread {
		t.Fatal("new shell started unread")
	}
	now := time.Now()
	s.SetOverlay(&Overlay{
		Destination: "acp",
		Status:      StatusWaiting,
		Attention:   &Attention{Kind: attentionkind.Done, Source: SourceAgent, Since: now},
	})
	if !s.Info().Unread {
		t.Fatal("overlay attention did not mark shell unread")
	}
	if !s.SetUnread(false) || s.Info().Unread {
		t.Fatal("SetUnread(false) did not clear shell unread")
	}
	// Unchanged overlay does not re-mark unread.
	s.SetOverlay(&Overlay{
		Destination: "acp",
		Status:      StatusWaiting,
		Attention:   &Attention{Kind: attentionkind.Done, Source: SourceAgent, Since: now},
	})
	if s.Info().Unread {
		t.Fatal("unchanged overlay re-marked shell unread")
	}
}
