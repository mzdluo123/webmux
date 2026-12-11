//go:build !linux && !windows

package ptycore

import (
	"os"
	"os/exec"

	"github.com/creack/pty"
	"github.com/rainchan/webmux/internal/procpeek"
)

func StartPTY(cmd *exec.Cmd, size *pty.Winsize) (*os.File, error) {
	return pty.StartWithSize(cmd, size)
}
func ReleaseLeader(_ int)          {}
func ReapAdopted(_ procpeek.Table) {}
func StartChild(cmd *exec.Cmd) error {
	return cmd.Start()
}
