package pathutil

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

var ErrCloneUnsupported = errors.New("filesystem clone unavailable")

func CloneUnsupported(err error) bool {
	return errors.Is(err, ErrCloneUnsupported) || errors.Is(err, syscall.EXDEV) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOTTY)
}

// ProbeClone tests the volume used for the initial working directory.
func ProbeClone(dir string) (result string) {
	tmp, err := MakeTemporaryDirectory(dir, ".webmux-reflink-")
	if err != nil {
		return "unknown"
	}
	defer func() {
		if tmp.Remove() != nil {
			result = "unknown"
		}
	}()
	src, dst := filepath.Join(tmp.Path(), "source"), filepath.Join(tmp.Path(), "copy")
	data := bytes.Repeat([]byte("w"), 65536)
	if err = os.WriteFile(src, data, 0600); err != nil {
		return "unknown"
	}
	if err = CloneFile(src, dst, 0600); CloneUnsupported(err) {
		return "unsupported"
	} else if err != nil {
		return "unknown"
	}
	if err = os.WriteFile(dst, []byte("changed"), 0600); err != nil {
		return "unknown"
	}
	content, err := os.ReadFile(src)
	if err != nil || !bytes.Equal(content, data) {
		return "unknown"
	}
	return "enabled"
}
