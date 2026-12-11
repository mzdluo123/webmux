//go:build linux || darwin

package session

import (
	"os"

	"github.com/rainchan/webmux/internal/ptycore"
)

func (s *Session) resizePTYLocked(cols, rows uint16) error {
	if s.run == nil {
		return ErrNoRun
	}
	if s.run.backend != nil {
		return s.run.backend.Resize(cols, rows)
	}
	if s.run.terminal == nil {
		return os.ErrInvalid
	}
	return ptycore.ResizePTY(s.run.terminal, cols, rows)
}
