//go:build windows

package localclient

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func isNotRunningErr(path string, err error) bool {
	if errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, windows.WSAECONNREFUSED) ||
		errors.Is(err, windows.WSAENETDOWN) ||
		errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return true
	}
	if path != "" {
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return true
		}
	}
	return false
}
