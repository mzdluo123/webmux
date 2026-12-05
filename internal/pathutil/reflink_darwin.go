package pathutil

import (
	"os"

	"golang.org/x/sys/unix"
)

func CloneFile(src, dst string, _ os.FileMode) error {
	return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW)
}
