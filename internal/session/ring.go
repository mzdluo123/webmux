package session

import "github.com/rainchan/webmux/internal/ptycore"

type RingBuffer = ptycore.RingBuffer

var ErrRingCapacity = ptycore.ErrRingCapacity

func NewRingBuffer(capacity int) (*RingBuffer, error) {
	return ptycore.NewRingBuffer(capacity)
}
