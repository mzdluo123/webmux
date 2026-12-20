//go:build linux

// Package fleetlocal defines the private, launch-inherited local socket binding.
// It does not dial, listen, authorize sessions, or replace the ordinary worker socket.
package fleetlocal

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	WorkerFD    = 5
	WorkerDir   = "/run/webmux-multi/node-workers"
	OrdinaryDir = "/run/webmux-multi/workers"
)

var errInvalid = errors.New("invalid private worker listener binding")

// PairPath derives the fleet listener from the existing worker's exact generation.
// It never accepts a caller-provided directory or alternate spelling of the UID.
func PairPath(ordinary string, uid uint32) (string, error) {
	if uid == 0 || uid == ^uint32(0) || filepath.Clean(ordinary) != ordinary ||
		filepath.Dir(ordinary) != OrdinaryDir {
		return "", errInvalid
	}
	base := filepath.Base(ordinary)
	gen, ok := strings.CutPrefix(base, strconv.FormatUint(uint64(uid), 10)+"-")
	gen, suffix := strings.CutSuffix(gen, ".sock")
	if !ok || !suffix || len(gen) != 32 || strings.ToLower(gen) != gen {
		return "", errInvalid
	}
	if _, err := hex.DecodeString(gen); err != nil {
		return "", errInvalid
	}
	return filepath.Join(WorkerDir, base), nil
}

// CheckDirectory allows stat/search of a known path after dropping privileges,
// not directory enumeration or write access by ordinary worker accounts.
func CheckDirectory(gid uint32) error {
	st, err := os.Lstat(WorkerDir)
	if err != nil || !st.IsDir() || st.Mode() != os.ModeDir|0751 {
		return errInvalid
	}
	return checkOwner(st, gid)
}

func CheckSocketPath(path string, gid uint32) error {
	if filepath.Dir(path) != WorkerDir || filepath.Clean(path) != path {
		return errInvalid
	}
	st, err := os.Lstat(path)
	if err != nil || st.Mode() != os.ModeSocket|0660 {
		return errInvalid
	}
	return checkOwner(st, gid)
}

func checkOwner(st os.FileInfo, gid uint32) error {
	info, ok := st.Sys().(*syscall.Stat_t)
	if !ok || gid == 0 || gid == ^uint32(0) || info.Uid != 0 || info.Gid != gid {
		return errInvalid
	}
	return nil
}

// ProtectListener validates the inherited kernel socket, without rebinding it.
// Set CLOEXEC before any PAM/NSS helper or terminal process can be executed.
func ProtectListener(fd int, want string) error {
	if fd < 3 || !filepath.IsAbs(want) || filepath.Clean(want) != want {
		return errInvalid
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, syscall.FD_CLOEXEC); errno != 0 {
		return errInvalid
	}
	proto, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if err != nil || proto != syscall.SOCK_STREAM {
		return errInvalid
	}
	on, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ACCEPTCONN)
	if err != nil || on != 1 {
		return errInvalid
	}
	sa, err := syscall.Getsockname(fd)
	unix, ok := sa.(*syscall.SockaddrUnix)
	if err != nil || !ok || unix.Name != want {
		return errInvalid
	}
	return nil
}
