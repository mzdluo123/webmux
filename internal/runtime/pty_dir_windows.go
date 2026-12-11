//go:build windows

package runtime

import "errors"

func PTYDir(_ string, _ func(string) string) (string, error) {
	return "", errors.New("pty sidecar sockets are unsupported on windows")
}

func PTYSocketPath(_, _ string) (string, string) { return "", "" }
