//go:build !windows

package localclient

import (
	"errors"
	"syscall"
)

func isNotRunningErr(_ string, err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}
