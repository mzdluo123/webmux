package session

import (
	"errors"
	"testing"
)

func TestStrictResumeRequiresMatchingRunGeneration(t *testing.T) {
	s := &Session{info: Info{Generation: "current"}}
	for _, gen := range []string{"", "old"} {
		if _, err := s.AttachClientForRun(AttachOptions{}, gen); !errors.Is(err, ErrRunGeneration) {
			t.Fatal(gen, err)
		}
	}
	if _, err := s.AttachClientForRun(AttachOptions{}, "current"); !errors.Is(err, ErrNoRun) {
		t.Fatal(err)
	}
	if _, err := s.AttachClient(AttachOptions{}); !errors.Is(err, ErrNoRun) {
		t.Fatal(err)
	}
}
