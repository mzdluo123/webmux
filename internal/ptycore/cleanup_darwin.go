//go:build darwin

package ptycore

// EnableReaper is a no-op on macOS where launchd adopts orphaned descendants.
func EnableReaper() error { return nil }
