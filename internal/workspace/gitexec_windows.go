//go:build windows

package workspace

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/rainchan/webmux/internal/session"
	"golang.org/x/sys/windows"
)

func gitProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
}

func cancelGitProcessGroup(cmd *exec.Cmd) error {
	return killGitProcessGroup(cmd)
}

func killGitProcessGroup(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return os.ErrProcessDone
	}
	session.CleanupOrphan(cmd.Process.Pid, "")
	if err := cmd.Process.Kill(); err != nil {
		return os.ErrProcessDone
	}
	return nil
}
