//go:build windows

package worktreefs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

// ReadEntry reads the regular file or symlink at relPath inside rootPath
// without following symlinks. A missing path is not an error.
func ReadEntry(rootPath, relPath string, maxBytes int64) (Snapshot, error) {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return Snapshot{}, err
	}
	parent, err := openParentRoot(rootPath, dirs, false)
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = parent.Close() }()
	return readEntryIn(parent, base, maxBytes)
}

func readEntryIn(parent *os.Root, name string, maxBytes int64) (Snapshot, error) {
	info, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := parent.Readlink(name)
		if err != nil {
			return Snapshot{}, err
		}
		return Snapshot{Exists: true, Symlink: true, Content: []byte(target)}, nil
	}
	if !info.Mode().IsRegular() {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrOccupied, name)
	}
	f, err := parent.Open(name)
	if err != nil {
		return Snapshot{}, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return Snapshot{}, err
	}
	if !os.SameFile(info, opened) {
		return Snapshot{}, fmt.Errorf("%w: file replaced while reading", ErrStale)
	}
	content, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return Snapshot{}, err
	}
	if int64(len(content)) > maxBytes {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrTooLarge, name)
	}
	return Snapshot{Exists: true, Perm: opened.Mode().Perm(), Content: content}, nil
}

// Publish atomically replaces relPath with next after verifying that the path
// still holds expect. A path expected to be absent is created exclusively, so
// a file that appears concurrently is never overwritten.
func Publish(rootPath, relPath string, expect Expect, next Entry, maxBytes int64) error {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return err
	}
	parent, err := openParentRoot(rootPath, dirs, true)
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()

	current, err := readEntryIn(parent, base, maxBytes)
	if err != nil {
		return err
	}
	if !expect.matches(current) {
		return fmt.Errorf("%w: %s", ErrStale, base)
	}
	if !current.Exists && next.Symlink {
		return exclusiveResult(parent.Symlink(string(next.Content), base), base)
	}

	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	staged := ".webmux-patch-" + hex.EncodeToString(random[:])
	defer func() { _ = parent.Remove(staged) }()
	if next.Symlink {
		err = parent.Symlink(string(next.Content), staged)
	} else {
		err = stageRegularIn(parent, staged, current, next)
	}
	if err != nil {
		return err
	}
	if current.Exists {
		return renameInRoot(parent, staged, base)
	}
	err = parent.Link(staged, base)
	if err != nil && !errors.Is(err, os.ErrExist) {
		// The filesystem has no hard links; fall back to the same
		// check-then-rename window WriteRegular has.
		err = renameInRoot(parent, staged, base)
	}
	return exclusiveResult(err, base)
}

func stageRegularIn(parent *os.Root, name string, current Snapshot, next Entry) error {
	perm := os.FileMode(0o666)
	switch {
	case current.Exists && !current.Symlink:
		perm = replacedPerm(current.Perm, next.Executable)
	case next.Perm != 0:
		perm = next.Perm.Perm()
	case next.Executable:
		perm = 0o777
	}
	f, err := parent.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(next.Content)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func exclusiveResult(err error, base string) error {
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s appeared on disk", ErrStale, base)
	}
	return err
}
