package ptycore

import (
	"errors"
	"sync"
)

const initialRingAlloc = 64 * 1024

// RingBuffer retains the newest maxCap bytes without interpreting terminal
// output. Backing storage grows on demand up to maxCap so idle sessions do not
// reserve the full scrollback budget up front. Offsets count every byte ever
// written.
type RingBuffer struct {
	mu     sync.RWMutex
	maxCap int
	data   []byte
	next   int
	size   int
	total  uint64
}

// ErrRingCapacity rejects a ring that cannot retain any output.
var ErrRingCapacity = errors.New("ring capacity must be positive")

func NewRingBuffer(capacity int) (*RingBuffer, error) {
	if capacity < 1 {
		return nil, ErrRingCapacity
	}
	return &RingBuffer{maxCap: capacity}, nil
}

func (r *RingBuffer) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total += uint64(len(p))
	if len(p) >= r.maxCap {
		p = p[len(p)-r.maxCap:]
		if len(r.data) < r.maxCap {
			r.data = make([]byte, r.maxCap)
		}
		copy(r.data, p)
		r.next = 0
		r.size = len(p)
		return
	}
	r.growLocked(r.size + len(p))
	n := copy(r.data[r.next:], p)
	copy(r.data, p[n:])
	r.next = (r.next + len(p)) % len(r.data)
	r.size = min(len(r.data), r.size+len(p))
}

func (r *RingBuffer) growLocked(needed int) {
	if needed <= len(r.data) || len(r.data) >= r.maxCap {
		return
	}
	target := len(r.data)
	if target == 0 {
		target = min(r.maxCap, max(initialRingAlloc, needed))
	}
	for target < needed && target < r.maxCap {
		target = min(r.maxCap, target*2)
	}
	buf := make([]byte, target)
	// Before reaching maxCap the buffer has never wrapped, so retained bytes
	// are stored linearly in r.data[:r.size].
	copy(buf, r.data[:r.size])
	r.data = buf
	r.next = r.size % len(r.data)
}

func (r *RingBuffer) Snapshot() []byte {
	return r.SnapshotWithPrefix(nil)
}

// Range reports the absolute offsets of the oldest retained byte and of the
// end of output. A start above zero means older history was overwritten.
func (r *RingBuffer) Range() (start, end uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.total - uint64(r.size), r.total
}

// SnapshotWithPrefix assembles the protocol header and history in one allocation.
func (r *RingBuffer) SnapshotWithPrefix(prefix []byte) []byte {
	out, _, _ := r.SnapshotWithPrefixAndRange(prefix, 0)
	return out
}

// SnapshotWithPrefixAndRange atomically captures up to maxBytes retained bytes
// (from the oldest retained byte, or all retained bytes when maxBytes <= 0)
// together with the exact ring range [start, end] under a single read lock.
func (r *RingBuffer) SnapshotWithPrefixAndRange(prefix []byte, maxBytes int) (out []byte, start, end uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	start, end = r.total-uint64(r.size), r.total
	avail := r.size
	if maxBytes > 0 && avail > maxBytes {
		avail = maxBytes
	}
	return r.copyLocked(prefix, 0, avail), start, end
}

// SinceWithPrefix returns the retained bytes from offset onwards. An expired
// or future offset returns nil without allocating a snapshot that is discarded.
func (r *RingBuffer) SinceWithPrefix(prefix []byte, offset uint64) (out []byte, ok bool) {
	out, _, _, ok = r.SinceWithPrefixAndRange(prefix, offset, 0)
	return out, ok
}

// SinceWithPrefixAndRange atomically captures up to maxBytes retained bytes
// starting at offset (or all remaining bytes when maxBytes <= 0) together with
// the exact ring range [start, end] under a single read lock.
func (r *RingBuffer) SinceWithPrefixAndRange(prefix []byte, offset uint64, maxBytes int) (out []byte, start, end uint64, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	start, end = r.total-uint64(r.size), r.total
	if offset < start || offset > end {
		return nil, start, end, false
	}
	avail := int(end - offset)
	if maxBytes > 0 && avail > maxBytes {
		avail = maxBytes
	}
	return r.copyLocked(prefix, int(offset-start), avail), start, end, true
}

// Slice returns up to maxBytes retained bytes starting at offset, along with
// the current retained range [start, end]. If offset is older than start, ok
// is false so callers can detect overflow.
func (r *RingBuffer) Slice(offset uint64, maxBytes int) (chunk []byte, start, end uint64, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	start, end = r.total-uint64(r.size), r.total
	if offset < start || offset > end {
		return nil, start, end, false
	}
	avail := int(end - offset)
	if maxBytes > 0 && avail > maxBytes {
		avail = maxBytes
	}
	if avail == 0 {
		return nil, start, end, true
	}
	return r.copyLocked(nil, int(offset-start), avail), start, end, true
}

// SliceInto copies up to min(len(dst), maxBytes) retained bytes starting at
// offset directly into dst without allocating, returning bytes copied and the
// ring range [start, end].
func (r *RingBuffer) SliceInto(dst []byte, offset uint64, maxBytes int) (n int, start, end uint64, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	start, end = r.total-uint64(r.size), r.total
	if offset < start || offset > end {
		return 0, start, end, false
	}
	avail := int(end - offset)
	if maxBytes > 0 && avail > maxBytes {
		avail = maxBytes
	}
	if avail > len(dst) {
		avail = len(dst)
	}
	if avail == 0 {
		return 0, start, end, true
	}
	r.copyIntoLocked(dst[:avail], int(offset-start), avail)
	return avail, start, end, true
}

func (r *RingBuffer) copyLocked(prefix []byte, skip, length int) []byte {
	out := make([]byte, len(prefix)+length)
	copy(out, prefix)
	if length > 0 {
		r.copyIntoLocked(out[len(prefix):], skip, length)
	}
	return out
}

func (r *RingBuffer) copyIntoLocked(dst []byte, skip, length int) {
	first := (r.next - r.size + skip + len(r.data)) % len(r.data)
	if first+length <= len(r.data) {
		copy(dst, r.data[first:first+length])
		return
	}
	n := copy(dst, r.data[first:])
	copy(dst[n:], r.data[:length-n])
}
