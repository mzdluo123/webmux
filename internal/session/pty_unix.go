//go:build !windows

package session

import (
	"context"
	"os"
	"os/exec"
	"syscall"

	"github.com/rainchan/webmux/internal/ptycore"
)

type ptyHandle = *os.File

func startRunTerminal(id, cwd string, argv, env []string, cols, rows uint16) (*exec.Cmd, ptyHandle, error) {
	return ptycore.StartRunTerminal(id, cwd, argv, env, cols, rows)
}

func abortRunTerminal(cmd *exec.Cmd, _ ptyHandle, id string) {
	ptycore.AbortRunTerminal(cmd, id)
}

func writeTerminal(ctx context.Context, term ptyHandle, p []byte) (int, error) {
	return ptycore.WriteTerminal(ctx, term, p)
}

func (r *run) pid() int {
	if r == nil {
		return 0
	}
	if r.backend != nil {
		return r.backend.ChildPID()
	}
	if r.cmd == nil || r.cmd.Process == nil {
		return 0
	}
	return r.cmd.Process.Pid
}

func (r *run) hangup(_ string) {
	if r.backend != nil {
		r.backend.Hangup()
		return
	}
	if pid := r.pid(); pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGHUP)
	}
}

func (r *run) cleanup(id string) {
	if r.backend != nil {
		r.backend.Cleanup()
		return
	}
	if pid := r.pid(); pid > 0 {
		cleanupProcesses(pid, id)
	}
}

func (r *run) force(id string) {
	if r.backend != nil {
		r.backend.ForceKill()
		return
	}
	if pid := r.pid(); pid > 0 {
		forceSession(pid, id)
	}
}

func (r *run) waitProcess() int {
	if r.backend != nil {
		return r.backend.Wait()
	}
	err := r.cmd.Wait()
	releaseLeader(r.cmd.Process.Pid)
	return exitCode(r.cmd, err)
}

func exitCode(cmd *exec.Cmd, err error) int {
	return ptycore.ExitCode(cmd, err)
}

func sidecarAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
