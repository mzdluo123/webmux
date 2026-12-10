//go:build windows

package session

import "os"

func (s *Session) resizePTYLocked(cols, rows uint16) error {
	if s.run == nil {
		return ErrNoRun
	}
	if s.run.terminal == nil {
		return os.ErrInvalid
	}
	return s.run.terminal.Resize(cols, rows)
}
