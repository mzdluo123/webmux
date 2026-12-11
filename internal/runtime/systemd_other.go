//go:build !linux

package runtime

func InSystemdServiceCgroup() bool { return false }
