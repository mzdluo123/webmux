//go:build webmux_e2e

package main

import "flag"

func init() {
	registerE2EFlags = func(flags *flag.FlagSet, disabled *bool) {
		flags.BoolVar(disabled, "insecure-no-auth", false, "disable authentication for isolated browser fixtures")
	}
}
