//go:build !windows

package worktreefs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// ReadEntry reads the regular file or symlink at relPath inside rootPath
// without following symlinks. A missing path is not an error.
func ReadEntry(rootPath, relPath string, maxBytes int64) (Snapshot, error) {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return Snapshot{}, err
	}
	dirfd, err := openParentDir(rootPath, dirs, false)
	if errors.Is(err, unix.ENOENT) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = unix.Close(dirfd) }()
	return readEntryAt(dirfd, base, maxBytes)
}

func readEntryAt(dirfd int, name string, maxBytes int64) (Snapshot, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return Snapshot{}, nil
		}
		return Snapshot{}, err
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFLNK:
		buf := make([]byte, unix.PathMax)
		n, err := unix.Readlinkat(dirfd, name, buf)
		if err != nil {
			return Snapshot{}, err
		}
		return Snapshot{Exists: true, Symlink: true, Content: buf[:n]}, nil
	case unix.S_IFREG:
	default:
		return Snapshot{}, fmt.Errorf("%w: %s", ErrOccupied, name)
	}
	// O_NONBLOCK keeps a FIFO swapped in after the stat from blocking the open.
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Fstat(fd, &st); err != nil {
		return Snapshot{}, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return Snapshot{}, fmt.Errorf("%w: file replaced while reading", ErrStale)
	}
	if st.Size > maxBytes {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrTooLarge, name)
	}
	content := make([]byte, 0, st.Size+1)
	for {
		if len(content) == cap(content) {
			content = append(content, 0)[:len(content)]
		}
		n, err := unix.Read(fd, content[len(content):cap(content)])
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return Snapshot{}, err
		}
		if n == 0 {
			break
		}
		content = content[:len(content)+n]
		if int64(len(content)) > maxBytes {
			return Snapshot{}, fmt.Errorf("%w: %s", ErrTooLarge, name)
		}
	}
	return Snapshot{Exists: true, Perm: os.FileMode(st.Mode & 0o777), Content: content}, nil
}

// Publish atomically replaces relPath with next after verifying that the path
// still holds expect. A path expected to be absent is created exclusively, so
// a file that appears concurrently is never overwritten.
func Publish(rootPath, relPath string, expect Expect, next Entry, maxBytes int64) error {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return err
	}
	dirfd, err := openParentDir(rootPath, dirs, true)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(dirfd) }()

	current, err := readEntryAt(dirfd, base, maxBytes)
	if err != nil {
		return err
	}
	if !expect.matches(current) {
		return fmt.Errorf("%w: %s", ErrStale, base)
	}
	if !current.Exists && next.Symlink {
		return exclusiveResult(unix.Symlinkat(string(next.Content), dirfd, base), base)
	}

	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	staged := ".webmux-patch-" + hex.EncodeToString(random[:])
	defer func() { _ = unix.Unlinkat(dirfd, staged, 0) }()
	if next.Symlink {
		err = unix.Symlinkat(string(next.Content), dirfd, staged)
	} else {
		err = stageRegularAt(dirfd, staged, current, next)
	}
	if err != nil {
		return err
	}
	if current.Exists {
		err = unix.Renameat(dirfd, staged, dirfd, base)
	} else {
		err = unix.Linkat(dirfd, staged, dirfd, base, 0)
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS) {
			// The filesystem has no hard links; fall back to the same
			// check-then-rename window WriteRegular has.
			err = unix.Renameat(dirfd, staged, dirfd, base)
		}
	}
	if err != nil {
		return exclusiveResult(err, base)
	}
	_ = unix.Fsync(dirfd)
	return nil
}

func stageRegularAt(dirfd int, name string, current Snapshot, next Entry) error {
	mode := uint32(0o666)
	if next.Executable {
		mode = 0o777
	}
	fd, err := unix.Openat(dirfd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
	if err != nil {
		return err
	}
	if err = writeAllFD(fd, next.Content); err == nil {
		switch {
		case current.Exists && !current.Symlink:
			err = unix.Fchmod(fd, uint32(replacedPerm(current.Perm, next.Executable)))
		case next.Perm != 0:
			err = unix.Fchmod(fd, uint32(next.Perm.Perm()))
		}
	}
	if err == nil {
		err = unix.Fsync(fd)
	}
	if closeErr := unix.Close(fd); err == nil {
		err = closeErr
	}
	return err
}

func exclusiveResult(err error, base string) error {
	if errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("%w: %s appeared on disk", ErrStale, base)
	}
	return err
}
