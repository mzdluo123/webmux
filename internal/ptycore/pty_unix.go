//go:build !windows

package ptycore

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// StartRunTerminal launches argv in a new PTY of the requested grid and
// converts the master descriptor into a netpoll-participating file.
func StartRunTerminal(id, cwd string, argv, env []string, cols, rows uint16) (*exec.Cmd, *os.File, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = cwd
	cmd.Env = env
	f, err := StartPTY(cmd, &pty.Winsize{Rows: rows, Cols: cols})
	if err != nil {
		return nil, nil, err
	}
	pollable, err := PollablePTY(f)
	if err != nil {
		_ = f.Close()
		AbortRunTerminal(cmd, id)
		return nil, nil, err
	}
	return cmd, pollable, nil
}

func AbortRunTerminal(cmd *exec.Cmd, id string) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Wait()
	ReleaseLeader(cmd.Process.Pid)
	CleanupProcesses(cmd.Process.Pid, id)
}

// PollablePTY duplicates original as a nonblocking descriptor so os.NewFile
// registers it with Go's netpoller without retaining two finalizers on one fd.
func PollablePTY(original *os.File) (*os.File, error) {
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

func WriteTerminal(ctx context.Context, term *os.File, p []byte) (int, error) {
	deadline, _ := ctx.Deadline()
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

func ExitCode(cmd *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	if cmd == nil || cmd.ProcessState == nil {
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
