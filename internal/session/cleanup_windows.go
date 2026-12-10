//go:build windows

package session

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	sidecarJobsMu sync.Mutex
	sidecarJobs   = map[int]windows.Handle{}
)

func enableReaper() error { return nil }

// createKillOnCloseJob creates a Windows Job Object configured with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so every descendant process terminates
// when the job is explicitly terminated or when webmux exits.
func createKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func registerSidecarJob(pid int, job windows.Handle) {
	if pid <= 0 || job == 0 {
		return
	}
	sidecarJobsMu.Lock()
	sidecarJobs[pid] = job
	sidecarJobsMu.Unlock()
}

func takeSidecarJob(pid int) windows.Handle {
	sidecarJobsMu.Lock()
	job := sidecarJobs[pid]
	delete(sidecarJobs, pid)
	sidecarJobsMu.Unlock()
	return job
}

func terminateSidecarJob(pid int) {
	if job := takeSidecarJob(pid); job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
}

func cleanupProcesses(pid int, _ string) {
	terminateSidecarJob(pid)
}

// CleanupOrphan terminates the tracked Job Object (or process) for pid.
func CleanupOrphan(pid int, _ string) bool {
	terminateSidecarJob(pid)
	return true
}

func forceSession(pid int, _ string) {
	terminateSidecarJob(pid)
}
