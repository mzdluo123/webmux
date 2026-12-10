//go:build windows

package hybrid

import (
	"os"
	"strconv"
	"time"

	"github.com/rainchan/webmux/internal/procpeek"
	"github.com/rainchan/webmux/internal/runtime"
	"golang.org/x/sys/windows"
)

const orphanTerminateWait = 2 * time.Second

func handleStartNS(h windows.Handle) (int64, bool) {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return 0, false
	}
	return creation.Nanoseconds(), true
}

func cleanupRecordOrphans(_ string, pid int, identity *runtime.Identity) bool {
	if pid <= 0 || identity == nil || pid == os.Getpid() {
		return true
	}
	current, err := runtime.ProcessIdentity(pid)
	if err != nil || current != *identity {
		return true
	}
	rootStartNS, err := strconv.ParseInt(identity.Start, 10, 64)
	if err != nil || rootStartNS <= 0 {
		return true
	}

	pids := procpeek.ProcessTree(pid)
	access := uint32(windows.PROCESS_TERMINATE | windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE)
	var handles []windows.Handle
	defer func() {
		for _, h := range handles {
			_ = windows.CloseHandle(h)
		}
	}()

	// Terminate descendants first, then the root process, re-verifying each
	// handle's creation time before calling TerminateProcess to prevent PID reuse.
	for i := len(pids) - 1; i >= 0; i-- {
		targetPID := pids[i]
		if targetPID == os.Getpid() || targetPID <= 0 {
			continue
		}
		h, openErr := windows.OpenProcess(access, false, uint32(targetPID))
		if openErr != nil {
			continue
		}
		startNS, ok := handleStartNS(h)
		if !ok {
			_ = windows.CloseHandle(h)
			continue
		}
		if targetPID == pid {
			if startNS != rootStartNS {
				_ = windows.CloseHandle(h)
				continue
			}
		} else if startNS < rootStartNS {
			_ = windows.CloseHandle(h)
			continue
		}
		_ = windows.TerminateProcess(h, 1)
		handles = append(handles, h)
	}

	deadline := time.Now().Add(orphanTerminateWait)
	for _, h := range handles {
		rem := time.Until(deadline)
		if rem < 0 {
			rem = 0
		}
		r, waitErr := windows.WaitForSingleObject(h, uint32(rem.Milliseconds()))
		if waitErr != nil || r != windows.WAIT_OBJECT_0 {
			return false
		}
	}
	if cur, curErr := runtime.ProcessIdentity(pid); curErr == nil && cur == *identity {
		return false
	}
	return true
}
