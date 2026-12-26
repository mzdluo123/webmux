//go:build linux

package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestOptInTerminalLimitConcurrentAndReclaim(t *testing.T) {
	const cap = 2
	m := NewManager(Options{DefaultCwd: t.TempDir(), MaxSessions: cap, ScrollbackBytes: 128 << 10})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		m.ShutdownWithOptions(ctx, ShutdownOptions{KillSessions: true})
	})
	type result struct {
		item *Session
		err  error
	}
	const attempts = 10
	results := make(chan result, attempts)
	start := make(chan struct{})
	var group sync.WaitGroup
	in := CreateInput{Cmd: []string{"/bin/sh", "-c", "exec /bin/sleep 30"}}
	group.Add(attempts)
	for range attempts {
		go func() {
			defer group.Done()
			<-start
			item, err := m.Create(in)
			results <- result{item: item, err: err}
		}()
	}
	close(start)
	group.Wait()
	close(results)
	var opened []*Session
	var denied int
	for r := range results {
		switch {
		case r.err == nil:
			opened = append(opened, r.item)
		case errors.Is(r.err, ErrSessionLimit):
			denied++
		default:
			t.Fatalf("unexpected create error: %v", r.err)
		}
	}
	if len(opened) != cap || denied != attempts-cap || len(m.List()) != cap {
		t.Fatalf("created %d, capped %d, registered %d", len(opened), denied, len(m.List()))
	}
	if _, err := m.CreateShell(ShellInput{CreateInput: in}, nil); !errors.Is(err, ErrSessionLimit) {
		t.Fatalf("driver-owned shell sidestepped admission: %v", err)
	}
	chosen := opened[0]
	if err := m.Close(chosen.ID()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chosen.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("terminal close did not complete")
	}
	replacement, err := m.Create(in)
	if err != nil {
		t.Fatalf("slot should be available once the closed process exits: %v", err)
	}
	if replacement.ID() == chosen.ID() || len(m.List()) != cap {
		t.Fatal("reclaim did not replace the closed terminal")
	}
	if _, err := m.Get(chosen.ID()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed session still consumes retained buffer: %v", err)
	}
	if other, err := m.Get(opened[1].ID()); err != nil || other.Info().Status == StatusExited {
		t.Fatalf("reclaim affected a live terminal: %v", err)
	}
}

func TestZeroTerminalLimitLeavesLegacyUncapped(t *testing.T) {
	m := NewManager(Options{DefaultCwd: t.TempDir()})
	t.Cleanup(func() { m.Shutdown(context.Background()) })
	for range 20 {
		if _, err := m.CreateShell(ShellInput{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(m.List()); n != 20 {
		t.Fatalf("zero-value option restricted stock session management: %d", n)
	}
}
