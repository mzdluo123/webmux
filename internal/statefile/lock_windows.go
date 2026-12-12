//go:build windows

package statefile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const ioReparseTagAFUnix = 0x80000023

type fileAttributeTagInfo struct {
	FileAttributes uint32
	ReparseTag     uint32
}

func openPrivate(path string, write bool) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	access := uint32(windows.GENERIC_READ)
	disp := uint32(windows.OPEN_EXISTING)
	if write {
		access = windows.GENERIC_READ | windows.GENERIC_WRITE | windows.WRITE_DAC
		disp = windows.OPEN_ALWAYS
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	flags := uint32(windows.FILE_ATTRIBUTE_NORMAL | windows.FILE_FLAG_OPEN_REPARSE_POINT)
	var h windows.Handle
	attempts := 1
	if !write {
		attempts = 10
	}
	for i := range attempts {
		h, err = windows.CreateFile(p, access, share, nil, disp, flags, 0)
		if err == nil {
			break
		}
		if i+1 < attempts && (errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			// Fail fast if the target is a directory or non-regular entry rather
			// than sleeping through retries on ERROR_ACCESS_DENIED.
			if info, statErr := os.Lstat(path); statErr == nil && !info.Mode().IsRegular() {
				return nil, &os.PathError{Op: "open", Path: path, Err: syscall.EINVAL}
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	ft, ftErr := windows.GetFileType(h)
	if ftErr != nil || ft != windows.FILE_TYPE_DISK {
		_ = windows.CloseHandle(h)
		return nil, &os.PathError{Op: "open", Path: path, Err: syscall.EINVAL}
	}
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		_ = windows.CloseHandle(h)
		return nil, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	if fi.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		_ = windows.CloseHandle(h)
		return nil, &os.PathError{Op: "open", Path: path, Err: syscall.EINVAL}
	}
	return os.NewFile(uintptr(h), path), nil
}

// createStagedFile creates a unique staging file in dir with a protected
// user-only DACL applied atomically at creation time so plaintext state bytes
// are never written under inherited permissive ACLs.
func createStagedFile(dir, pattern string) (stagedFile, error) {
	if pattern == "" {
		pattern = ".state-*"
	}
	if strings.ContainsAny(pattern, `/\`) {
		return nil, &os.PathError{Op: "createtemp", Path: pattern, Err: syscall.EINVAL}
	}
	prefix, suffix, hasStar := strings.Cut(pattern, "*")
	if !hasStar {
		prefix, suffix = pattern, ""
	}
	sd, err := buildPrivateSD(false)
	if err != nil {
		return nil, err
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(sd)

	sa := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	access := uint32(windows.GENERIC_READ | windows.GENERIC_WRITE | windows.WRITE_DAC)
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	flags := uint32(windows.FILE_ATTRIBUTE_NORMAL)

	for range 10000 {
		var rnd [8]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return nil, err
		}
		name := filepath.Join(dir, prefix+hex.EncodeToString(rnd[:])+suffix)
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return nil, &os.PathError{Op: "createtemp", Path: name, Err: err}
		}
		h, err := windows.CreateFile(p, access, share, sa, windows.CREATE_NEW, flags, 0)
		if errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
			h, err = windows.CreateFile(p, access, share, nil, windows.CREATE_NEW, flags, 0)
		}
		if errors.Is(err, windows.ERROR_FILE_EXISTS) {
			continue
		}
		if err != nil {
			return nil, &os.PathError{Op: "createtemp", Path: name, Err: err}
		}
		return os.NewFile(uintptr(h), name), nil
	}
	return nil, &os.PathError{Op: "createtemp", Path: dir, Err: os.ErrExist}
}

func lockFile(f *os.File) error {
	defer runtime.KeepAlive(f)
	var ol windows.Overlapped
	return windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &ol,
	)
}

func unlockFile(f *os.File) {
	defer runtime.KeepAlive(f)
	var ol windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &ol)
}

// syncDir verifies the parent directory exists. Windows FlushFileBuffers
// rejects read-only directory handles with ERROR_ACCESS_DENIED; NTFS journals
// metadata renames on its own.
func syncDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return syscall.ENOTDIR
	}
	return nil
}

func renameFile(oldpath, newpath string) error {
	// Staging and publication share a directory. Root.Rename requests POSIX
	// replacement on NTFS so open readers can finish on the previous file.
	dir, err := os.OpenRoot(filepath.Dir(newpath))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	oldName, newName := filepath.Base(oldpath), filepath.Base(newpath)
	for attempt := range 25 {
		err = dir.Rename(oldName, newName)
		if err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		// Never retry replacing an existing directory.
		if info, statErr := dir.Lstat(newName); statErr == nil && info.IsDir() {
			return err
		}
		if attempt < 24 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	return err
}

func linkFile(oldpath, newpath string) error { return os.Link(oldpath, newpath) }

// tightenPrivateDir tightens a state directory, allowing an explicitly
// symlinked state directory (matching Unix os.Chmod on openStore).
func tightenPrivateDir(dir string) error { return setDirDACL(dir, true) }

// TightenPrivateDir tightens a private directory without following a symlink
// or directory junction at its final path component.
func TightenPrivateDir(dir string) error { return setDirDACL(dir, false) }

// TightenPrivateSocket tightens a local AF_UNIX socket file without following
// non-socket reparse points.
func TightenPrivateSocket(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	h, err := windows.CreateFile(p, windows.WRITE_DAC|windows.READ_CONTROL, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var tag fileAttributeTagInfo
	if err := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&tag)), uint32(unsafe.Sizeof(tag))); err != nil {
		return err
	}
	if tag.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || tag.ReparseTag != ioReparseTagAFUnix {
		return syscall.EINVAL
	}
	return applyPrivateACLToHandle(h, false)
}

func tightenPrivateFile(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	h, err := windows.CreateFile(p, windows.WRITE_DAC|windows.READ_CONTROL, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		return err
	}
	if fi.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return syscall.EINVAL
	}
	return applyPrivateACLToHandle(h, false)
}

func tightenPrivateOpenFile(f *os.File) error {
	defer runtime.KeepAlive(f)
	if err := f.Chmod(Perm); err != nil {
		return err
	}
	return applyPrivateACLToHandle(windows.Handle(f.Fd()), false)
}

func setDirDACL(dir string, followSymlink bool) error {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	flags := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS)
	if !followSymlink {
		flags |= windows.FILE_FLAG_OPEN_REPARSE_POINT
	}
	h, err := windows.CreateFile(p, windows.WRITE_DAC|windows.READ_CONTROL, share, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		return err
	}
	if !followSymlink && fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return syscall.EINVAL
	}
	if fi.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return syscall.ENOTDIR
	}
	return applyPrivateACLToHandle(h, true)
}

func applyPrivateACLToHandle(h windows.Handle, isDir bool) error {
	acl, err := buildPrivateACL(isDir)
	if err != nil {
		return err
	}
	err = windows.SetSecurityInfo(
		h,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil,
	)
	if errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
		return nil
	}
	return err
}

func buildPrivateSD(isDir bool) (*windows.SECURITY_DESCRIPTOR, error) {
	acl, err := buildPrivateACL(isDir)
	if err != nil {
		return nil, err
	}
	absSD, err := windows.NewSecurityDescriptor()
	if err != nil {
		return nil, err
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(acl)
	if err := absSD.SetDACL(acl, true, false); err != nil {
		return nil, err
	}
	if err := absSD.SetControl(windows.SE_DACL_PROTECTED, windows.SE_DACL_PROTECTED); err != nil {
		return nil, err
	}
	return absSD.ToSelfRelative()
}

func buildPrivateACL(isDir bool) (*windows.ACL, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	systemSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return nil, err
	}
	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(user.User.Sid)
	pinner.Pin(systemSID)

	inheritance := uint32(windows.NO_INHERITANCE)
	if isDir {
		inheritance = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	entries := []windows.EXPLICIT_ACCESS{
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       inheritance,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_USER,
				TrusteeValue: windows.TrusteeValueFromSID(user.User.Sid),
			},
		},
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       inheritance,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
				TrusteeValue: windows.TrusteeValueFromSID(systemSID),
			},
		},
	}
	return windows.ACLFromEntries(entries, nil)
}
