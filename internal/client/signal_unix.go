//go:build !windows

package client

import (
	"syscall"

	"github.com/rainchan/webmux/internal/runtime"
)

func terminateProcess(pid int, _ runtime.Identity) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

func killProcess(pid int, _ runtime.Identity) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}
