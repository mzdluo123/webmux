//go:build windows

package localclient

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestIsNotRunningErrWindows(t *testing.T) {
	for _, err := range []error{
		os.ErrNotExist,
		windows.WSAECONNREFUSED,
		windows.WSAENETDOWN,
		windows.ERROR_FILE_NOT_FOUND,
		windows.ERROR_PATH_NOT_FOUND,
	} {
		if !isNotRunningErr("", err) {
			t.Errorf("isNotRunningErr(%v) = false, want true", err)
		}
	}
	if isNotRunningErr("", windows.WSAEACCES) {
		t.Error("isNotRunningErr(WSAEACCES) = true, want false")
	}
}
