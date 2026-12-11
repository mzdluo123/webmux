//go:build windows

package ptyd

import (
	"errors"
	"io"
)

func Run(_ io.Reader, _ io.Writer) error {
	return errors.New("webmux ptyd is unsupported on native windows")
}
