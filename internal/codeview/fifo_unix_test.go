//go:build !windows

package codeview

import "golang.org/x/sys/unix"

func makeFIFO(path string) {
	_ = unix.Mkfifo(path, 0600)
}
