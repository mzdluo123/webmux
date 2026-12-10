//go:build windows

package client

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/rainchan/webmux/internal/runtime"
	"golang.org/x/sys/windows"
)

func terminateProcess(pid int, identity runtime.Identity) error {
	return killProcess(pid, identity)
}

// killProcess opens pid with both query and terminate rights and re-verifies
// its creation time and executable path on the same handle before calling
// TerminateProcess, eliminating the PID-reuse TOCTOU window.
func killProcess(pid int, identity runtime.Identity) error {
	if pid <= 0 {
		return fmt.Errorf("%w: invalid PID %d", runtime.ErrNoProcess, pid)
	}
	access := uint32(windows.PROCESS_TERMINATE | windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE)
	h, err := windows.OpenProcess(access, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return fmt.Errorf("%w: PID %d", runtime.ErrNoProcess, pid)
		}
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if r, waitErr := windows.WaitForSingleObject(h, 0); waitErr != nil || r != uint32(windows.WAIT_TIMEOUT) {
		return fmt.Errorf("%w: PID %d has exited", runtime.ErrNoProcess, pid)
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return err
	}
	start := strconv.FormatInt(created.Nanoseconds(), 10)
	if identity.Start != "" && start != identity.Start {
		return fmt.Errorf("%w: PID %d was reused", runtime.ErrNoProcess, pid)
	}
	if identity.Exe != "" {
		exe, err := queryImageName(h)
		if err != nil {
			return err
		}
		if exe != identity.Exe {
			return fmt.Errorf("%w: PID %d executable mismatch", runtime.ErrNoProcess, pid)
		}
	}
	return windows.TerminateProcess(h, 1)
}

func queryImageName(h windows.Handle) (string, error) {
	for n := uint32(windows.MAX_PATH); ; n *= 2 {
		if n > windows.MAX_LONG_PATH {
			n = windows.MAX_LONG_PATH
		}
		buf := make([]uint16, n)
		size := n
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
		if err == nil {
			return windows.UTF16ToString(buf[:size]), nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || n >= windows.MAX_LONG_PATH {
			return "", err
		}
	}
}
