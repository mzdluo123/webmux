//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// sun_path is 108 bytes including the terminating NUL.
const maxSocketPath = 107

// ProcessIdentity combines the boot-relative start time with the executable
// path, ignoring the " (deleted)" suffix an upgraded binary leaves behind.
func ProcessIdentity(pid int) (Identity, error) {
	start, err := ProcessStart(pid)
	if err != nil {
		return Identity{}, err
	}
	exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return Identity{}, fmt.Errorf("read executable of PID %d: %w", pid, err)
	}
	return Identity{Start: start, Exe: strings.TrimSuffix(exe, " (deleted)")}, nil
}

// ProcessStart returns the boot-relative start time in clock ticks. Any error
// other than ErrNoProcess leaves open whether the process is running.
func ProcessStart(pid int) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) {
		return "", fmt.Errorf("%w: PID %d", ErrNoProcess, pid)
	}
	if err != nil {
		return "", fmt.Errorf("read status of PID %d: %w", pid, err)
	}
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return "", fmt.Errorf("parse /proc/%d/stat", pid)
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 20 {
		return "", fmt.Errorf("parse /proc/%d/stat", pid)
	}
	if fields[0] == "Z" || fields[0] == "X" {
		return "", fmt.Errorf("%w: PID %d has exited", ErrNoProcess, pid)
	}
	return fields[19], nil
}

// PeerCred returns the effective UID and PID of the connected process.
func PeerCred(conn *net.UnixConn) (uid, pid int, err error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, 0, err
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, 0, err
	}
	if credErr != nil {
		return 0, 0, credErr
	}
	return int(cred.Uid), int(cred.Pid), nil
}
