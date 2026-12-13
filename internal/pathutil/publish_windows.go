//go:build windows

package pathutil

import "golang.org/x/sys/windows"

// PublishDirectory atomically moves a sibling directory without replacing any
// existing destination. MoveFileEx without MOVEFILE_REPLACE_EXISTING fails if
// the destination already exists (directory, file, or reparse point).
func PublishDirectory(from, to string) error {
	fromPtr, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toPtr, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(fromPtr, toPtr, 0)
}
