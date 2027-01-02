//go:build !linux && !windows

package main

import "io"

func multiServiceDispatch(_ []string, _, _ io.Writer) (int, bool) { return 0, false }
