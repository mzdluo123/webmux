//go:build !darwin && !linux

package pathutil

import "os"

func CloneFile(_, _ string, _ os.FileMode) error { return ErrCloneUnsupported }
