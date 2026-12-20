package multiregistry

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Registry, *Control, *Control) {
	t.Helper()
	r, err := New([]Worker{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.Connect("a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Connect("b")
	if err != nil {
		t.Fatal(err)
	}
	return r, a, b
}

func TestEnrollmentAndGeneration(t *testing.T) {
	r, a, _ := fixture(t)
	if _, err := r.Connect("not-enrolled"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unexpected unknown worker result: %v", err)
	}
	if _, err := r.Connect("a"); !errors.Is(err, ErrBusy) {
		t.Fatalf("duplicate control should not replace the live owner: %v", err)
	}
	old, err := r.Issue(a, Attachment{"session", "request"}, time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	r.Disconnect(a)
	replacement, err := r.Connect("a")
	if err != nil {
		t.Fatal(err)
	}
	r.Disconnect(a)
	if r.Lookup("a") != replacement {
		t.Fatal("stale disconnect removed replacement")
	}
	if _, err := r.Claim(replacement, old, time.Unix(11, 0)); !errors.Is(err, ErrAttachment) {
		t.Fatalf("token must not cross connection generations: %v", err)
	}
	if got := r.LiveWorkers(); len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("unexpected live directory: %+v", got)
	}
}

func TestClaimBoundAndSingleUse(t *testing.T) {
	r, a, b := fixture(t)
	now := time.Unix(10, 0)
	request := Attachment{"session", "request"}
	token, err := r.Issue(a, request, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Claim(b, token, now); !errors.Is(err, ErrAttachment) {
		t.Fatalf("wrong worker should not claim: %v", err)
	}
	var successes atomic.Int64
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			v, err := r.Claim(a, token, now)
			if err == nil && v == request {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if n := successes.Load(); n != 1 {
		t.Fatalf("expected exactly one successful claim, got %d", n)
	}
}

func TestExpiryQuotaAndCancellation(t *testing.T) {
	r, a, b := fixture(t)
	now := time.Unix(10, 0)
	for range MaxPendingPerWorker {
		if _, err := r.Issue(a, Attachment{"one", "request"}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Issue(a, Attachment{"one", "request"}, now); !errors.Is(err, ErrBusy) {
		t.Fatalf("worker quota should reject new attachment: %v", err)
	}
	token, err := r.Issue(b, Attachment{"two", "request"}, now)
	if err != nil {
		t.Fatal(err)
	}
	r.CancelSession("one")
	if _, err := r.Issue(a, Attachment{"one", "later"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Claim(b, token, now.Add(AttachmentTTL)); !errors.Is(err, ErrAttachment) {
		t.Fatalf("exact expiry boundary should fail closed: %v", err)
	}
	r.Expire(now.Add(AttachmentTTL))
	if len(r.pending) != 0 || len(a.pending) != 0 || len(b.pending) != 0 {
		t.Fatal("expired attachments not released")
	}
}
