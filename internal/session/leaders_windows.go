//go:build windows

package session

import (
	"os/exec"

	"github.com/rainchan/webmux/internal/procpeek"
	"golang.org/x/sys/windows"
)

func releaseLeader(pid int) {
	if job := takeSidecarJob(pid); job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func reapAdopted(_ procpeek.Table) {}

// startChild starts a sidecar command and attaches it to a Windows Job Object
// so stopping the sidecar tears down its entire process tree.
func startChild(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	if cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	job, err := createKillOnCloseJob()
	if err != nil {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	assignErr := windows.AssignProcessToJobObject(job, h)
	_ = windows.CloseHandle(h)
	if assignErr != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	registerSidecarJob(cmd.Process.Pid, job)
	return nil
}
