//go:build windows

package ptyproto

import "context"

func CleanupAll(_ context.Context, _ string) int { return 0 }

func LiveSidecarPIDs(_ string) map[int]string { return nil }
