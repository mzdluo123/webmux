package ptycore

import (
	"bytes"
	"testing"
	"time"
)

func TestRingBufferGrowAndWrap(t *testing.T) {
	if _, err := NewRingBuffer(0); err != ErrRingCapacity {
		t.Fatalf("err = %v, want ErrRingCapacity", err)
	}
	r, err := NewRingBuffer(200 * 1024)
	if err != nil {
		t.Fatal(err)
	}
	if start, end := r.Range(); start != 0 || end != 0 {
		t.Fatalf("empty range = %d..%d", start, end)
	}
	if len(r.data) != 0 {
		t.Fatalf("idle ring allocated %d bytes", len(r.data))
	}

	first := bytes.Repeat([]byte("a"), 1024)
	r.Write(first)
	if len(r.data) != initialRingAlloc {
		t.Fatalf("grown alloc = %d, want %d", len(r.data), initialRingAlloc)
	}
	if !bytes.Equal(r.Snapshot(), first) {
		t.Fatal("snapshot mismatch after initial write")
	}

	second := bytes.Repeat([]byte("b"), 100*1024)
	r.Write(second)
	if start, end := r.Range(); start != 0 || end != uint64(len(first)+len(second)) {
		t.Fatalf("range after growth = %d..%d", start, end)
	}
	chunk, start, end, ok := r.Slice(uint64(len(first)), 32*1024)
	if !ok || start != 0 || end != uint64(len(first)+len(second)) || len(chunk) != 32*1024 || chunk[0] != 'b' {
		t.Fatalf("slice = len=%d range=%d..%d ok=%v", len(chunk), start, end, ok)
	}

	third := bytes.Repeat([]byte("c"), 150*1024)
	r.Write(third)
	start, end = r.Range()
	wantTotal := uint64(len(first) + len(second) + len(third))
	if end != wantTotal || start != wantTotal-200*1024 {
		t.Fatalf("wrapped range = %d..%d, want %d..%d", start, end, wantTotal-200*1024, wantTotal)
	}
	if _, _, _, ok := r.Slice(0, 16); ok {
		t.Fatal("expired offset should return ok=false")
	}
	tail, ok := r.SinceWithPrefix([]byte{0}, end-10)
	if !ok || len(tail) != 11 || tail[0] != 0 || !bytes.Equal(tail[1:], bytes.Repeat([]byte("c"), 10)) {
		t.Fatalf("tail mismatch: ok=%v len=%d", ok, len(tail))
	}
}

func TestProbeScannerChunkedAndStrings(t *testing.T) {
	var scanner ProbeScanner
	var probes, da1s int
	input := "\x1b]7501;?\x07hello\x1bPignored\x1b]7501;?\x07\x1b[c\x1b\\\x1b[c\x1b[0c\x1b]7501;?\x1b\\"
	for i := range len(input) {
		scanner.Feed([]byte{input[i]}, func() { probes++ }, func() { da1s++ })
	}
	if probes != 2 || da1s != 2 {
		t.Fatalf("probes=%d da1s=%d, want 2 and 2", probes, da1s)
	}
}

func TestSubmissionLogSnapshotRoundTrip(t *testing.T) {
	now := time.Now().Truncate(time.Millisecond)
	var log SubmissionLog
	log.Add("sub-old", "client-a", now.Add(-SubmissionRetention-time.Second))
	rec := log.Add("sub-1", "client-a", now)
	rec.Status.State = SubmissionWritten

	snap := log.Snapshot(now)
	if len(snap) != 1 || snap[0].Status.ID != "sub-1" || snap[0].Status.State != SubmissionWritten {
		t.Fatalf("snapshot = %+v", snap)
	}
	var restored SubmissionLog
	restored.LoadSnapshot(snap, now)
	got := restored.Get("sub-1", now)
	if got == nil || got.Status.State != SubmissionWritten {
		t.Fatalf("restored = %+v", got)
	}
}
