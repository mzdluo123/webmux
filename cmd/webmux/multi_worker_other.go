//go:build !linux && !windows

package main

import "io"

func multiWorkerDispatch(_ []string, _ io.Writer) (int, bool) { return 0, false }
