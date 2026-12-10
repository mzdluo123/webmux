//go:build !darwin && !linux && !windows

package historysource

import "os"

func fileIdentity(info os.FileInfo) string { return info.Name() }

func pathIdentity(_ string, info os.FileInfo) string { return fileIdentity(info) }

func openFileIdentity(_ *os.File, info os.FileInfo) string { return fileIdentity(info) }
