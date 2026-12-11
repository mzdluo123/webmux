//go:build linux

package ptycore

import (
	"sync"
	"syscall"
)

const prSetChildSubreaper = 36

var reaperOnce sync.Once
var reaperError error

// EnableReaper makes the current process a Linux child subreaper so killing a
// session tree never leaves orphaned descendants to PID 1.
func EnableReaper() error {
	reaperOnce.Do(func() {
		_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0, 0, 0, 0)
		if errno != 0 {
			reaperError = errno
		}
	})
	return reaperError
}
