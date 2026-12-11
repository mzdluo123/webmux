//go:build linux

package ptyd

import "golang.org/x/sys/unix"

// dup2 uses dup3 because linux/arm64 has no dup2 system call.
func dup2(from, to int) error { return unix.Dup3(from, to, 0) }
