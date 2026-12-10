//go:build !windows

package session

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

type ptyHandle = *os.File

func startRunTerminal(id, cwd string, argv, env []string, cols, rows uint16) (*exec.Cmd, ptyHandle, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = cwd
	cmd.Env = env
	f, err := startPTY(cmd, &pty.Winsize{Rows: rows, Cols: cols})
	if err != nil {
		return nil, nil, err
	}
	pollable, err := pollablePTY(f)
	if err != nil {
		_ = f.Close()
		abortRunTerminal(cmd, nil, id)
		return nil, nil, err
	}
	return cmd, pollable, nil
}

func abortRunTerminal(cmd *exec.Cmd, _ ptyHandle, id string) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Wait()
	releaseLeader(cmd.Process.Pid)
	cleanupProcesses(cmd.Process.Pid, id)
}

// A nonblocking descriptor handed to NewFile participates in Go's poller.
// Duplicating transfers ownership without retaining two File finalizers on one fd.
func pollablePTY(original *os.File) (*os.File, error) {
	syscall.ForkLock.RLock()
	fd, err := syscall.Dup(int(original.Fd()))
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	if err = syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	name := original.Name()
	if err = original.Close(); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	if err = f.SetReadDeadline(time.Time{}); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func writeTerminal(ctx context.Context, term ptyHandle, p []byte) (int, error) {
	deadline, _ := ctx.Deadline() // writeParts owns the entire input budget.
	if err := term.SetWriteDeadline(deadline); err != nil {
		return 0, err
	}
	cancelled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = term.SetWriteDeadline(time.Now())
		close(cancelled)
	})
	n, err := term.Write(p)
	if !stop() {
		<-cancelled
	}
	_ = term.SetWriteDeadline(time.Time{})
	return n, err
}

func (r *run) pid() int {
	if r == nil || r.cmd == nil || r.cmd.Process == nil {
		return 0
	}
	return r.cmd.Process.Pid
}

func (r *run) hangup(_ string) {
	if pid := r.pid(); pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGHUP)
	}
}

func (r *run) cleanup(id string) {
	if pid := r.pid(); pid > 0 {
		cleanupProcesses(pid, id)
	}
}

func (r *run) force(id string) {
	if pid := r.pid(); pid > 0 {
		forceSession(pid, id)
	}
}

func (r *run) waitProcess() int {
	err := r.cmd.Wait()
	releaseLeader(r.cmd.Process.Pid)
	return exitCode(r.cmd, err)
}

func exitCode(cmd *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	if cmd.ProcessState == nil {
		// Wait failed without a status (e.g. ECHILD).
		return -1
	}
	code := cmd.ProcessState.ExitCode()
	if code < 0 {
		if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok {
			code = 128 + int(status.Signal())
		}
	}
	return code
}

func sidecarAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
