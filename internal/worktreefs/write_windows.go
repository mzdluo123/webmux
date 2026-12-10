//go:build windows

package worktreefs

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// openParentRoot steps directory-by-directory through dirs using pinned
// *os.Root handles so subsequent single-segment operations cannot re-traverse
// an intermediate directory swapped for a symlink pointing inside the worktree
// (such as .git).
func openParentRoot(rootPath string, dirs []string, createMissing bool) (*os.Root, error) {
	info, err := os.Lstat(rootPath)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: worktree root is not a directory", ErrSymlink)
	}
	cur, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		dInfo, statErr := cur.Lstat(dir)
		if statErr != nil && createMissing && errors.Is(statErr, os.ErrNotExist) {
			if mkErr := cur.Mkdir(dir, 0o755); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
				_ = cur.Close()
				return nil, mkErr
			}
			dInfo, statErr = cur.Lstat(dir)
		}
		if statErr != nil {
			_ = cur.Close()
			return nil, statErr
		}
		if dInfo.Mode()&os.ModeSymlink != 0 || !dInfo.IsDir() {
			_ = cur.Close()
			return nil, fmt.Errorf("%w: %s is not a regular directory", ErrSymlink, dir)
		}
		next, openErr := cur.OpenRoot(dir)
		_ = cur.Close()
		if openErr != nil {
			return nil, openErr
		}
		if _, gitErr := next.Lstat(".git"); gitErr == nil {
			_ = next.Close()
			return nil, fmt.Errorf("%w: nested repository", ErrSymlink)
		}
		cur = next
	}
	return cur, nil
}

func readExistingDigest(parent *os.Root, name string, maxBytes int64) (exists bool, sum string, err error) {
	info, err := parent.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, "", nil
		}
		return false, "", err
	}
	if !info.Mode().IsRegular() {
		return true, "", fmt.Errorf("%w: target is not a regular file", ErrSymlink)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return true, "", fmt.Errorf("%w: target exceeds size limit", ErrStale)
	}
	f, err := parent.Open(name)
	if err != nil {
		return true, "", err
	}
	defer func() { _ = f.Close() }()
	openedInfo, err := f.Stat()
	if err != nil {
		return true, "", err
	}
	if !os.SameFile(info, openedInfo) {
		return true, "", fmt.Errorf("%w: target changed during read", ErrStale)
	}
	h := sha256.New()
	var r io.Reader = f
	if maxBytes > 0 {
		r = io.LimitReader(f, maxBytes+1)
	}
	n, err := io.Copy(h, r)
	if err != nil {
		return true, "", err
	}
	if maxBytes > 0 && n > maxBytes {
		return true, "", fmt.Errorf("%w: target exceeds size limit", ErrStale)
	}
	return true, hex.EncodeToString(h.Sum(nil)), nil
}

func renameInRoot(parent *os.Root, oldName, newName string) error {
	var err error
	for attempt := range 15 {
		err = parent.Rename(oldName, newName)
		if err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		if info, statErr := parent.Lstat(newName); statErr == nil && !info.Mode().IsRegular() {
			return err
		}
		if attempt < 14 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	return err
}

// WriteRegular atomically writes content to relPath inside rootPath using an
// exclusive temporary sibling inside a pinned parent *os.Root handle, after
// verifying expectedSHA256.
func WriteRegular(rootPath, relPath string, content []byte, executable bool, requireMatch bool, expectedSHA256 string, maxBytes int64) (string, error) {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return "", err
	}
	parent, err := openParentRoot(rootPath, dirs, true)
	if err != nil {
		return "", err
	}
	defer func() { _ = parent.Close() }()

	exists, currentSum, err := readExistingDigest(parent, base, maxBytes)
	if err != nil {
		return "", err
	}
	if requireMatch {
		if expectedSHA256 == "" && exists {
			return "", fmt.Errorf("%w: file unexpectedly appeared on disk", ErrStale)
		}
		if expectedSHA256 != "" && (!exists || currentSum != expectedSHA256) {
			return "", fmt.Errorf("%w: file digest changed on disk", ErrStale)
		}
	}

	perm := os.FileMode(0o644)
	if executable {
		perm = 0o755
	}
	var rnd [8]byte
	if _, rErr := rand.Read(rnd[:]); rErr != nil {
		return "", rErr
	}
	tmpName := ".webmux-merge-" + hex.EncodeToString(rnd[:])
	tf, err := parent.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return "", err
	}
	cleanup := true
	defer func() {
		if tf != nil {
			_ = tf.Close()
		}
		if cleanup {
			_ = parent.Remove(tmpName)
		}
	}()

	if _, err := tf.Write(content); err != nil {
		return "", err
	}
	if err := tf.Sync(); err != nil {
		return "", err
	}
	if err := tf.Close(); err != nil {
		tf = nil
		return "", err
	}
	tf = nil

	if err := renameInRoot(parent, tmpName, base); err != nil {
		return "", err
	}
	cleanup = false

	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:]), nil
}

// RemoveEntry unlinks a regular file or symlink at relPath inside rootPath
// without following symlinks; missing files succeed idempotently.
func RemoveEntry(rootPath, relPath string) error {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return err
	}
	parent, err := openParentRoot(rootPath, dirs, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() { _ = parent.Close() }()

	info, err := parent.Lstat(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("%w: target is not a regular file or symlink", ErrSymlink)
	}
	if err := parent.Remove(base); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// RemoveVerified unlinks a regular file or symlink at relPath inside rootPath
// ONLY if its on-disk content digest still matches expectedSHA256.
func RemoveVerified(rootPath, relPath, expectedSHA256 string, maxBytes int64) error {
	dirs, base, err := cleanSegments(relPath)
	if err != nil {
		return err
	}
	parent, err := openParentRoot(rootPath, dirs, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: file already removed", ErrStale)
		}
		return err
	}
	defer func() { _ = parent.Close() }()

	info, err := parent.Lstat(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: file already removed", ErrStale)
		}
		return err
	}
	switch {
	case info.Mode().IsRegular():
		exists, sum, rErr := readExistingDigest(parent, base, maxBytes)
		if rErr != nil {
			return rErr
		}
		if !exists || (expectedSHA256 != "" && sum != expectedSHA256) {
			return fmt.Errorf("%w: file digest changed on disk", ErrStale)
		}
	case info.Mode()&os.ModeSymlink != 0:
		target, lErr := parent.Readlink(base)
		if lErr != nil {
			return lErr
		}
		digest := sha256.Sum256([]byte(target))
		if expectedSHA256 != "" && hex.EncodeToString(digest[:]) != expectedSHA256 {
			return fmt.Errorf("%w: symlink target changed on disk", ErrStale)
		}
	default:
		return fmt.Errorf("%w: target is not a regular file or symlink", ErrSymlink)
	}
	return parent.Remove(base)
}
