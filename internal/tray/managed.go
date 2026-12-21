package tray

import (
	"context"

	"github.com/rainchan/webmux/internal/contract"
)

// ManagedService is a concrete backend (either Windows native NativeService or
// WSLService) controlled by TargetService and winui.
type ManagedService interface {
	Service
	Close()
	IsNative() bool
	TargetKey() string
	WSLTarget() (Target, bool)
	Tailscale(ctx context.Context) (contract.TailscaleStatus, error)
	SetTailscale(ctx context.Context, update contract.TailscaleSettingsUpdate) (contract.TailscaleStatus, error)
}
