//go:build windows

package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/rainchan/webmux/internal/statefile"
)

func tightenDir(dir string) error { return statefile.TightenPrivateDir(dir) }

// SocketPath is <state_dir>\run\webmux.sock, or a fixed name under
// %LOCALAPPDATA%\webmux (or %TEMP%\webmux) derived from the state directory
// when the default exceeds the AF_UNIX sun_path limit.
func SocketPath(stateDir string, getenv func(string) string) (string, error) {
	path := filepath.Join(Dir(stateDir), socketName)
	if len(path) <= maxSocketPath {
		return path, nil
	}
	sum := sha256.Sum256([]byte(stateDir))
	name := hex.EncodeToString(sum[:])[:12] + ".sock"
	for _, key := range []string{"LOCALAPPDATA", "TEMP", "TMP"} {
		base := getenv(key)
		if base == "" {
			continue
		}
		candidate := filepath.Join(base, "webmux", name)
		if len(candidate) <= maxSocketPath {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: %s is longer than %d bytes and no short LOCALAPPDATA/TEMP fallback fits", ErrNoSocketPath, path, maxSocketPath)
}

// ListenSocket replaces a leftover AF_UNIX socket file and listens inside a
// user-private directory with a user-only DACL on the socket file.
func ListenSocket(path string) (net.Listener, error) {
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := statefile.TightenPrivateSocket(path); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return nil, err
	}
	return listener, nil
}

type peerListener struct {
	net.Listener
	sid string
}

// PeerListener closes connections from other Windows users before any byte is
// read or written, and records the peer PID of the rest.
func PeerListener(l net.Listener) net.Listener {
	sid, _ := currentUserSID()
	return &peerListener{Listener: l, sid: sid}
}

func (l *peerListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		unixConn, ok := conn.(*net.UnixConn)
		if !ok {
			_ = conn.Close()
			continue
		}
		sid, pid, err := PeerCred(unixConn)
		if err != nil || l.sid == "" || sid != l.sid {
			_ = conn.Close()
			continue
		}
		id, idErr := ProcessIdentity(pid)
		return &PeerConn{Conn: conn, PID: pid, Identity: id, IdentityFailed: idErr != nil}, nil
	}
}
