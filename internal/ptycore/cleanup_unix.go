//go:build linux || darwin

package ptycore

import (
	"os"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/procpeek"
)

// CleanupProcesses terminates every process belonging to terminal session pid
// or carrying environment marker id.
func CleanupProcesses(pid int, id string) {
	_ = CleanupOrphan(pid, id)
}

// CleanupOrphan terminates processes belonging to terminal session pid,
// environment marker id, and their descendant trees. It sends SIGHUP, polls up
// to 5 seconds, escalates to SIGKILL, and polls up to 2 seconds to report
// whether all matched processes have exited.
func CleanupOrphan(pid int, id string) bool {
	return cleanupOrphan(pid, id, false)
}

// CleanupOwnedProcesses is the per-session Sidecar variant of CleanupOrphan:
// because a dedicated ptyd subreaper only owns a single session, it also
// terminates direct children (PPID == self) even when they called setsid() and
// stripped WEBMUX_SESSION_ID.
func CleanupOwnedProcesses(pid int, id string) bool {
	return cleanupOrphan(pid, id, true)
}

func cleanupOrphan(pid int, id string, includeDirectChildren bool) bool {
	if pid <= 0 && id == "" && !includeDirectChildren {
		return true
	}
	self := os.Getpid()
	table := procpeek.Processes()
	ReapAdopted(table)
	targets := make(map[int]uint64)
	checked := make(map[int]uint64)
	var marker []byte
	if id != "" {
		marker = []byte("WEBMUX_SESSION_ID=" + id)
	}
	collectTargets(targets, checked, table, pid, marker, self, includeDirectChildren)
	if len(targets) == 0 {
		return true
	}
	signalTargets(targets, table, syscall.SIGHUP)
	if hasSessionMember(table, pid, self) {
		_ = syscall.Kill(-pid, syscall.SIGHUP)
	}
	start := time.Now()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		table = procpeek.Processes()
		ReapAdopted(table)
		for child, born := range targets {
			state, exists := table[child]
			if !exists || state.Start != born {
				delete(targets, child)
			}
		}
		collectTargets(targets, checked, table, pid, marker, self, includeDirectChildren)
		if len(targets) == 0 {
			return true
		}
		if time.Since(start) >= 5*time.Second {
			signalTargets(targets, table, syscall.SIGKILL)
		}
		if time.Since(start) >= 7*time.Second {
			latest := procpeek.Processes()
			ReapAdopted(latest)
			for child, born := range targets {
				if state, exists := latest[child]; exists && state.Start == born && state.State != 'Z' {
					return false
				}
			}
			return true
		}
		<-ticker.C
	}
}

func collectTargets(targets, checked map[int]uint64, table procpeek.Table, pid int, marker []byte, self int, includeDirectChildren bool) {
	for child, state := range table {
		if child <= 0 || child == self {
			continue
		}
		if _, known := targets[child]; known {
			continue
		}
		owned := (pid > 0 && state.SID == pid) || (includeDirectChildren && state.PPID == self)
		if !owned && marker != nil && state.State != 'Z' {
			prevStart, seen := checked[child]
			if checked == nil || !seen || prevStart != state.Start {
				owned = procpeek.SessionMarked(child, marker)
				if !owned && checked != nil {
					checked[child] = state.Start
				}
			}
		}
		if owned {
			targets[child] = state.Start
		}
	}
	if len(targets) == 0 {
		return
	}
	children := make(map[int][]int, len(table)/4)
	for child, state := range table {
		if child <= 0 || child == self {
			continue
		}
		if _, known := targets[child]; !known {
			children[state.PPID] = append(children[state.PPID], child)
		}
	}
	queue := make([]int, 0, len(targets))
	for t := range targets {
		queue = append(queue, t)
	}
	for i := 0; i < len(queue); i++ {
		parentPID := queue[i]
		parent, exists := table[parentPID]
		if !exists || parent.Start != targets[parentPID] {
			continue
		}
		for _, child := range children[parentPID] {
			if _, known := targets[child]; known {
				continue
			}
			targets[child] = table[child].Start
			queue = append(queue, child)
		}
	}
}

func hasSessionMember(table procpeek.Table, pid, self int) bool {
	if pid <= 0 || pid == self {
		return false
	}
	for child, state := range table {
		if child > 0 && child != self && state.SID == pid && state.State != 'Z' {
			return true
		}
	}
	return false
}

func signalTargets(targets map[int]uint64, table procpeek.Table, signal syscall.Signal) {
	for pid, born := range targets {
		if state, exists := table[pid]; exists && state.Start == born && state.State != 'Z' {
			_ = syscall.Kill(pid, signal)
		}
	}
}

func ForceSession(pid int, id string) {
	forceSession(pid, id, false)
}

// ForceOwnedSession sends SIGKILL immediately to the session tree plus any
// direct children adopted by a dedicated per-session Sidecar subreaper.
func ForceOwnedSession(pid int, id string) {
	forceSession(pid, id, true)
}

func forceSession(pid int, id string, includeDirectChildren bool) {
	self := os.Getpid()
	table := procpeek.Processes()
	ReapAdopted(table)
	targets := make(map[int]uint64)
	var marker []byte
	if id != "" {
		marker = []byte("WEBMUX_SESSION_ID=" + id)
	}
	collectTargets(targets, nil, table, pid, marker, self, includeDirectChildren)
	signalTargets(targets, table, syscall.SIGKILL)
	if hasSessionMember(table, pid, self) {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
