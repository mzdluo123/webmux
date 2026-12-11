//go:build linux

package ptycore

import (
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/creack/pty"
	"github.com/rainchan/webmux/internal/procpeek"
)

var leaderMu sync.Mutex
var managedLeaders = make(map[int]struct{})

// StartPTY registers the started child PID under the same lock as ReapAdopted
// so a short-lived command cannot be reaped before cmd.Wait sees it.
func StartPTY(cmd *exec.Cmd, size *pty.Winsize) (*os.File, error) {
	leaderMu.Lock()
	defer leaderMu.Unlock()
	f, err := pty.StartWithSize(cmd, size)
	if err == nil {
		managedLeaders[cmd.Process.Pid] = struct{}{}
	}
	return f, err
}

func ReleaseLeader(pid int) {
	leaderMu.Lock()
	delete(managedLeaders, pid)
	leaderMu.Unlock()
}

// ReapAdopted reaps adopted zombie children without taking any managed leader's
// Wait result.
func ReapAdopted(table procpeek.Table) {
	self := os.Getpid()
	var zombies []int
	for pid, state := range table {
		if state.PPID == self && state.State == 'Z' {
			zombies = append(zombies, pid)
		}
	}
	if len(zombies) == 0 {
		return
	}
	leaderMu.Lock()
	defer leaderMu.Unlock()
	for _, pid := range zombies {
		if _, managed := managedLeaders[pid]; managed {
			continue
		}
		var status syscall.WaitStatus
		_, _ = syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
	}
}

func StartChild(cmd *exec.Cmd) error {
	leaderMu.Lock()
	defer leaderMu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	managedLeaders[cmd.Process.Pid] = struct{}{}
	return nil
}
