package jsonutil

import (
	"bufio"
	"errors"
)

// ReadLine returns the next line including its newline. A line longer than
// maxBytes is consumed and returned empty, so callers can skip it and go on.
func ReadLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	discarding := false
	for {
		frag, err := r.ReadSlice('\n')
		if !discarding {
			if len(buf)+len(frag) > maxBytes {
				buf = nil
				discarding = true
			} else {
				buf = append(buf, frag...)
			}
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return buf, err
		}
	}
}
