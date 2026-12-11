//go:build windows

package localclient

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func isNotRunningErr(err error) bool {
	return errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, windows.WSAECONNREFUSED) ||
		errors.Is(err, windows.WSAENETDOWN) ||
		errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}
