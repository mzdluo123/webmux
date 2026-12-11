//go:build !linux && !windows

package session

import (
	"os/exec"

	"github.com/rainchan/webmux/internal/procpeek"
	"github.com/rainchan/webmux/internal/ptycore"
)

func releaseLeader(pid int)          { ptycore.ReleaseLeader(pid) }
func reapAdopted(t procpeek.Table)   { ptycore.ReapAdopted(t) }
func startChild(cmd *exec.Cmd) error { return ptycore.StartChild(cmd) }
