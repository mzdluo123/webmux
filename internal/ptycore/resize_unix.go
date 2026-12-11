//go:build linux || darwin

package ptycore

import (
	"os"

	"golang.org/x/sys/unix"
)

// ResizePTY pins the PTY descriptor against concurrent close/reuse and applies
// TIOCSWINSZ so the kernel notifies the foreground job.
func ResizePTY(term *os.File, cols, rows uint16) error {
	if term == nil {
		return os.ErrInvalid
	}
	raw, err := term.SyscallConn()
	if err != nil {
		return err
	}
	var resizeErr error
	err = raw.Control(func(fd uintptr) {
		resizeErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows})
	})
	if err != nil {
		return err
	}
	return resizeErr
}
