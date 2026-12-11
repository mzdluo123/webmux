//go:build linux

package session

import "github.com/rainchan/webmux/internal/ptycore"

func enableReaper() error { return ptycore.EnableReaper() }
