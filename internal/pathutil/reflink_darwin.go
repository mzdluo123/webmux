package pathutil

import (
	"golang.org/x/sys/unix"
	"os"
)

func CloneFile(src, dst string, _ os.FileMode) error {
	return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW)
}
