package session

import "testing"

func TestPinLiveFleetRunDoesNotFollowReplacement(t *testing.T) {
	a := make(chan struct{})
	b := make(chan struct{})
	s := &Session{info: Info{ID: "terminal", Generation: "first"}, run: &run{done: a}}
	first, ok := s.PinLiveFleetRun()
	if !ok || first.ID() != "terminal" || first.Generation() != "first" {
		t.Fatal("first running terminal was not pinned")
	}
	close(a)
	if _, ok := s.PinLiveFleetRun(); ok {
		t.Fatal("ended PTY was pinned")
	}
	s.mu.Lock()
	s.run = &run{done: b}
	s.info.Generation = "second"
	s.mu.Unlock()
	second, ok := s.PinLiveFleetRun()
	if !ok || second.Generation() != "second" || second.Done() != b || first.Done() != a {
		t.Fatal("old pin followed replacement")
	}
	s.mu.Lock()
	s.run.moved = true
	s.mu.Unlock()
	if _, ok := s.PinLiveFleetRun(); ok {
		t.Fatal("retiring PTY was pinned")
	}
}
