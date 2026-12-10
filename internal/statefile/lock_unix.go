//go:build linux || darwin

package statefile

import (
	"os"
	"syscall"
)

func openPrivate(path string, write bool) (*os.File, error) {
	flags := syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_CLOEXEC
	if write {
		flags = syscall.O_CREAT | syscall.O_RDWR | syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_CLOEXEC
	}
	fd, err := syscall.Open(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = syscall.EINVAL
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func createStagedFile(dir, pattern string) (stagedFile, error) {
	return os.CreateTemp(dir, pattern)
}

func lockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

func unlockFile(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	_ = d.Close()
	return err
}

func renameFile(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }

func linkFile(oldpath, newpath string) error { return os.Link(oldpath, newpath) }

func tightenPrivateDir(dir string) error { return os.Chmod(dir, 0700) }

func tightenPrivateFile(path string) error { return os.Chmod(path, Perm) }

func tightenPrivateOpenFile(f *os.File) error { return f.Chmod(Perm) }

// TightenPrivateDir tightens a private directory without following a symlink
// at its final path component (on Windows; Unix enforces 0700).
func TightenPrivateDir(dir string) error { return os.Chmod(dir, 0700) }

// TightenPrivateSocket tightens a local control socket file.
func TightenPrivateSocket(path string) error { return os.Chmod(path, Perm) }
