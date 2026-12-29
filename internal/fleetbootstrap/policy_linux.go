//go:build linux

package fleetbootstrap

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ReadNodePolicyFile reads one root:node-group 0640 policy via the same opened
// descriptor whose owner and mode were verified. Ancestors are root-owned and
// not group/world writable, and no component may be a symlink.
func ReadNodePolicyFile(path string, gid uint32, limit int64) ([]byte, error) {
	if gid == 0 || gid == ^uint32(0) || (os.Geteuid() != 0 && uint32(os.Getegid()) != gid) {
		return nil, ErrUnavailable
	}
	return readPolicy(path, 0, gid, 0640, limit)
}

// ReadServiceFile reads a private config or credential owned by the service user.
func ReadServiceFile(path string, limit int64) ([]byte, error) {
	return readPolicy(path, uint32(os.Geteuid()), uint32(os.Getegid()), 0600, limit)
}

func readPolicy(path string, uid, gid, mode uint32, limit int64) ([]byte, error) {
	if limit <= 0 || limit > 1<<20 || !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, ErrUnavailable
	}
	parts := strings.Split(path[1:], "/")
	dir, err := syscall.Open("/", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = syscall.Close(dir) }()
	for _, part := range parts[:len(parts)-1] {
		var st syscall.Stat_t
		if syscall.Fstat(dir, &st) != nil || (st.Uid != 0 && st.Uid != uid) || st.Mode&0022 != 0 {
			return nil, ErrUnavailable
		}
		next, err := syscall.Openat(dir, part, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return nil, ErrUnavailable
		}
		_ = syscall.Close(dir)
		dir = next
	}
	var st syscall.Stat_t
	if syscall.Fstat(dir, &st) != nil || (st.Uid != 0 && st.Uid != uid) || st.Mode&0022 != 0 {
		return nil, ErrUnavailable
	}
	fd, err := syscall.Openat(dir, parts[len(parts)-1], syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, ErrUnavailable
	}
	f := os.NewFile(uintptr(fd), "fleet-node-policy")
	defer func() { _ = f.Close() }()
	if syscall.Fstat(fd, &st) != nil || st.Uid != uid || st.Gid != gid || st.Mode&syscall.S_IFMT != syscall.S_IFREG ||
		st.Mode&07777 != mode || st.Nlink != 1 || st.Size > limit {
		return nil, ErrUnavailable
	}
	content, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(content)) > limit {
		return nil, ErrUnavailable
	}
	return content, nil
}
