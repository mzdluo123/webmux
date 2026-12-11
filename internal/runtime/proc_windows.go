//go:build windows

package runtime

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// SOCKADDR_UN.sun_path is 108 bytes including the terminating NUL.
	maxSocketPath = 107
	stillActive   = 259
	// SIO_AF_UNIX_GETPEERPID = _WSAIOR(IOC_VENDOR, 256) from <afunix.h>.
	sioAFUnixGetPeerPID = windows.IOC_OUT | windows.IOC_VENDOR | 256
)

// ProcessIdentity combines the Windows process creation time with the full
// image path, rejecting exited processes and reused PIDs.
func ProcessIdentity(pid int) (Identity, error) {
	if pid <= 0 {
		return Identity{}, fmt.Errorf("%w: PID %d", ErrNoProcess, pid)
	}
	hasSync := true
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		hasSync = false
		h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			return Identity{}, fmt.Errorf("%w: PID %d", ErrNoProcess, pid)
		}
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if hasSync {
		r, waitErr := windows.WaitForSingleObject(h, 0)
		if waitErr != nil || r != uint32(windows.WAIT_TIMEOUT) {
			return Identity{}, fmt.Errorf("%w: PID %d has exited", ErrNoProcess, pid)
		}
	} else {
		var code uint32
		if err := windows.GetExitCodeProcess(h, &code); err != nil || code != stillActive {
			return Identity{}, fmt.Errorf("%w: PID %d has exited", ErrNoProcess, pid)
		}
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return Identity{}, fmt.Errorf("%w: PID %d: %w", ErrNoProcess, pid, err)
	}
	exe, err := QueryProcessImageName(h)
	if err != nil {
		return Identity{}, fmt.Errorf("read executable of PID %d: %w", pid, err)
	}
	return Identity{
		Start: strconv.FormatInt(created.Nanoseconds(), 10),
		Exe:   exe,
	}, nil
}

// QueryProcessImageName returns the full Win32 executable path of handle h,
// growing the UTF-16 buffer up to windows.MAX_LONG_PATH only when needed.
func QueryProcessImageName(h windows.Handle) (string, error) {
	for n := uint32(windows.MAX_PATH); ; n *= 2 {
		if n > windows.MAX_LONG_PATH {
			n = windows.MAX_LONG_PATH
		}
		buf := make([]uint16, n)
		size := n
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size)
		if err == nil {
			return windows.UTF16ToString(buf[:size]), nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || n >= windows.MAX_LONG_PATH {
			return "", err
		}
	}
}

// PeerCred returns the user SID and PID of the process connected to an AF_UNIX
// socket on Windows.
func PeerCred(conn *net.UnixConn) (sid string, pid int, err error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return "", 0, err
	}
	var peerPID uint32
	var bytesReturned uint32
	var ioctlErr error
	if err := raw.Control(func(fd uintptr) {
		ioctlErr = windows.WSAIoctl(
			windows.Handle(fd),
			sioAFUnixGetPeerPID,
			nil, 0,
			(*byte)(unsafe.Pointer(&peerPID)),
			uint32(unsafe.Sizeof(peerPID)),
			&bytesReturned,
			nil, 0,
		)
	}); err != nil {
		return "", 0, err
	}
	if ioctlErr != nil {
		return "", 0, ioctlErr
	}
	// Windows afunix.sys may leave bytesReturned as 0 even after writing peerPID.
	if (bytesReturned != 0 && bytesReturned != uint32(unsafe.Sizeof(peerPID))) || peerPID == 0 {
		return "", 0, fmt.Errorf("peer PID unavailable")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, peerPID)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		return "", 0, err
	}
	defer func() { _ = token.Close() }()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", 0, err
	}
	return user.User.Sid.String(), int(peerPID), nil
}

func currentUserSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}
