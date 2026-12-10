//go:build !windows

package session

import "os/exec"

func prepareSidecarCommand(path string, argv, _ []string, _ bool) (*exec.Cmd, error) {
	cmd := exec.Command(path, argv[1:]...)
	cmd.Args[0] = argv[0]
	// A new session is also a new process group, and its ID lets process
	// cleanup follow descendants without the shared session marker, which
	// would also match the shell's PTY run.
	cmd.SysProcAttr = sidecarAttr()
	return cmd, nil
}
