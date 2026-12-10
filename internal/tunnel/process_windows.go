//go:build windows

package tunnel

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// childAttr hides the console window and places cloudflared in its own process
// group. Windows has no Pdeathsig equivalent on SysProcAttr, so normal shutdown
// relies on Close() calling stopChild; hard termination of webmux requires
// external process-tree cleanup (matching darwin).
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
}

func stopChild(cmd *exec.Cmd) error {
	return cmd.Process.Kill()
}
