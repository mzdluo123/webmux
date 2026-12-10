//go:build !windows

package artifacts

import (
	"errors"
	"os"
	"strconv"
	"syscall"
)

func currentUserTag() string {
	return strconv.Itoa(os.Geteuid())
}

func createPrivateDir(p string) error {
	return os.Mkdir(p, 0o700)
}

func verifyPrivateDir(_ string, info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return errors.New("临时文件夹不属于当前用户")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("临时文件夹允许其他用户访问")
	}
	return nil
}
