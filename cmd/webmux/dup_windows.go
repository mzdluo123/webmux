//go:build windows

package main

import (
	"os"
	"runtime"

	"golang.org/x/sys/windows"
)

func redirectStdIO(f *os.File) error {
	defer runtime.KeepAlive(f)
	self := windows.CurrentProcess()
	var outH, errH windows.Handle
	if err := windows.DuplicateHandle(self, windows.Handle(f.Fd()), self, &outH, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return err
	}
	if err := windows.DuplicateHandle(self, windows.Handle(f.Fd()), self, &errH, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		_ = windows.CloseHandle(outH)
		return err
	}
	prevOut, _ := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err := windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, outH); err != nil {
		_ = windows.CloseHandle(outH)
		_ = windows.CloseHandle(errH)
		return err
	}
	if err := windows.SetStdHandle(windows.STD_ERROR_HANDLE, errH); err != nil {
		_ = windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, prevOut)
		_ = windows.CloseHandle(outH)
		_ = windows.CloseHandle(errH)
		return err
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout = os.NewFile(uintptr(outH), f.Name())
	os.Stderr = os.NewFile(uintptr(errH), f.Name())
	if oldOut != nil && oldOut != f {
		_ = oldOut.Close()
	}
	if oldErr != nil && oldErr != f && oldErr != oldOut {
		_ = oldErr.Close()
	}
	return nil
}
