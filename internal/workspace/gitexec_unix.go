//go:build !windows

package workspace

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func gitProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// Even git diff can hold index.lock during a stat refresh. Give Git's
// signal handler time to unlink it before WaitDelay forces termination.
func cancelGitProcessGroup(cmd *exec.Cmd) error {
	return signalGitProcessGroup(cmd, syscall.SIGTERM)
}

func killGitProcessGroup(cmd *exec.Cmd) error {
	return signalGitProcessGroup(cmd, syscall.SIGKILL)
}

func signalGitProcessGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd == nil || cmd.Process == nil {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
