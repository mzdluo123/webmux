//go:build windows

package historysource

import (
	"os"
	"runtime"
	"strconv"

	"golang.org/x/sys/windows"
)

func fileIdentity(info os.FileInfo) string { return info.Name() }

func openFileIdentity(f *os.File, info os.FileInfo) string {
	if f == nil {
		return fileIdentity(info)
	}
	defer runtime.KeepAlive(f)
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &fi); err != nil {
		return fileIdentity(info)
	}
	return strconv.FormatUint(uint64(fi.VolumeSerialNumber), 10) + ":" +
		strconv.FormatUint(uint64(fi.FileIndexHigh), 10) + ":" +
		strconv.FormatUint(uint64(fi.FileIndexLow), 10)
}

func pathIdentity(path string, info os.FileInfo) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fileIdentity(info)
	}
	h, err := windows.CreateFile(
		p,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return fileIdentity(info)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		return fileIdentity(info)
	}
	return strconv.FormatUint(uint64(fi.VolumeSerialNumber), 10) + ":" +
		strconv.FormatUint(uint64(fi.FileIndexHigh), 10) + ":" +
		strconv.FormatUint(uint64(fi.FileIndexLow), 10)
}
