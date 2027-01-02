package pathutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ErrTemporaryDirectoryUnowned means the handle could not verify the root identity.
var ErrTemporaryDirectoryUnowned = errors.New("temporary directory ownership cannot be verified")

// TemporaryDirectory owns precisely one directory allocated by this handle.
// It cannot be constructed from a client-supplied or persisted deletion path.
type TemporaryDirectory struct {
	path     string
	identity os.FileInfo
}

func MakeTemporaryDirectory(parent, prefix string) (*TemporaryDirectory, error) {
	path, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		return nil, err
	}
	identity, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return &TemporaryDirectory{path: path, identity: identity}, nil
}
func (d *TemporaryDirectory) Path() string { return d.path }

// WriteFile creates or replaces a private scratch file directly below the root.
func (d *TemporaryDirectory) WriteFile(name string, data []byte) (string, error) {
	path := filepath.Join(d.path, filepath.Base(name))
	return path, os.WriteFile(path, data, 0o600)
}

// Snapshot pins a regular file whose writers publish by rename. Readers must
// also replace by rename, never write in place: the fast path shares the inode.
func (d *TemporaryDirectory) Snapshot(source string) (string, error) {
	target := filepath.Join(d.path, filepath.Base(source))
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", source)
	}
	if os.Link(source, target) == nil {
		return target, nil
	}
	// The system temporary directory may be on a different filesystem.
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	info, err = in.Stat()
	if err == nil {
		_, err = io.Copy(out, in)
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		// Git compares files changed in the second an index was written only
		// when the index keeps its own time.
		err = os.Chtimes(target, info.ModTime(), info.ModTime())
	}
	return target, err
}

// Remove refuses a replaced root, including a symlink to someone else's data.
func (d *TemporaryDirectory) Remove() error {
	current, err := os.Lstat(d.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTemporaryDirectoryUnowned, err)
	}
	if !os.SameFile(d.identity, current) {
		return fmt.Errorf("%w: root was replaced", ErrTemporaryDirectoryUnowned)
	}
	return os.RemoveAll(d.path)
}
