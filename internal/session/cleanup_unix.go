//go:build linux || darwin

package session

import "github.com/rainchan/webmux/internal/ptycore"

func cleanupProcesses(pid int, id string) {
	ptycore.CleanupProcesses(pid, id)
}

// CleanupOrphan terminates processes belonging to terminal session pid,
// environment marker id, and their descendant trees.
func CleanupOrphan(pid int, id string) bool {
	return ptycore.CleanupOrphan(pid, id)
}

func forceSession(pid int, id string) {
	ptycore.ForceSession(pid, id)
}
