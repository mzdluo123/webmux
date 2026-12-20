//go:build linux

package fleetpubipc

import (
	"encoding/binary"
	"errors"
	"io"
)

const MaxFrameBytes = 512
const wireVersion byte = 1

type Kind byte

const (
	Hello Kind = 1
	Live  Kind = 2
	End   Kind = 3
)

var ErrFrame = errors.New("invalid publication frame")
var ErrSequence = errors.New("invalid publication transition")

// Frame is evidence only. No credential, path, user or policy is carried.
type Frame struct {
	Kind       Kind
	Generation string
	Sequence   uint64
	Terminal   string
	Run        string
}

func validRef(s string) bool {
	if len(s) == 0 || len(s) > 128 || s[0] == '-' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c == ':') {
			return false
		}
	}
	return true
}
func (f Frame) valid() bool {
	switch f.Kind {
	case Hello:
		return validGeneration(f.Generation) && f.Sequence == 0 && f.Terminal == "" && f.Run == ""
	case Live, End:
		return f.Generation == "" && f.Sequence != 0 && f.Sequence != ^uint64(0) && validRef(f.Terminal) && validRef(f.Run)
	default:
		return false
	}
}

// EncodeFrame returns one complete byte stream record. Caller controls I/O
// deadlines, serializes writes and closes the stream on any short write.
func EncodeFrame(f Frame) ([]byte, error) {
	if !f.valid() {
		return nil, ErrFrame
	}
	n := 2 + 32
	if f.Kind != Hello {
		n = 2 + 8 + 2 + len(f.Terminal) + len(f.Run)
	}
	b := make([]byte, n+2)
	binary.BigEndian.PutUint16(b, uint16(n))
	b[2], b[3] = wireVersion, byte(f.Kind)
	if f.Kind == Hello {
		copy(b[4:], f.Generation)
		return b, nil
	}
	binary.BigEndian.PutUint64(b[4:12], f.Sequence)
	b[12], b[13] = byte(len(f.Terminal)), byte(len(f.Run))
	copy(b[14:], f.Terminal)
	copy(b[14+len(f.Terminal):], f.Run)
	return b, nil
}
func ReadFrame(r io.Reader) (Frame, error) {
	var prefix [2]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return Frame{}, err
	}
	n := int(binary.BigEndian.Uint16(prefix[:]))
	if n < 2 || n > MaxFrameBytes-len(prefix) {
		return Frame{}, ErrFrame
	}
	var fixed [MaxFrameBytes - 2]byte
	b := fixed[:n]
	if _, err := io.ReadFull(r, b); err != nil {
		return Frame{}, err
	}
	if b[0] != wireVersion {
		return Frame{}, ErrFrame
	}
	f := Frame{Kind: Kind(b[1])}
	switch f.Kind {
	case Hello:
		if n != 34 {
			return Frame{}, ErrFrame
		}
		f.Generation = string(b[2:])
	case Live, End:
		if n < 12 {
			return Frame{}, ErrFrame
		}
		f.Sequence = binary.BigEndian.Uint64(b[2:10])
		x, y := int(b[10]), int(b[11])
		if 12+x+y != n {
			return Frame{}, ErrFrame
		}
		f.Terminal, f.Run = string(b[12:12+x]), string(b[12+x:n])
	default:
		return Frame{}, ErrFrame
	}
	if !f.valid() {
		return Frame{}, ErrFrame
	}
	return f, nil
}
