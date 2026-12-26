//go:build !linux

package main

import (
	"fmt"
	"io"
)

func fleetCoordinatorDispatch(args []string, stderr io.Writer) (int, bool) {
	if len(args) == 0 || args[0] != "fleet-coordinator" {
		return 0, false
	}
	_, _ = fmt.Fprintln(stderr, "fleet coordinator mode requires Linux")
	return 1, true
}
