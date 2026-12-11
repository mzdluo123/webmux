package main

import (
	"fmt"
	"io"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/ptyd"
)

func ptydCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "--spec-stdin" {
		_, _ = fmt.Fprintln(stderr, "webmux ptyd is an internal command invoked by webmux serve")
		return contract.ExitUsage
	}
	if err := ptyd.Run(stdin, stdout); err != nil {
		return contract.ExitError
	}
	return contract.ExitOK
}
