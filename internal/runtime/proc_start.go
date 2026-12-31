//go:build darwin || windows

package runtime

// ProcessStart returns the kernel's start time of pid. Any error other than
// ErrNoProcess leaves open whether the process is running.
func ProcessStart(pid int) (string, error) {
	identity, err := ProcessIdentity(pid)
	return identity.Start, err
}
