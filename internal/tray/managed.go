package tray

import (
	"context"

	"github.com/rainchan/webmux/internal/contract"
)

// HostEntry describes one aggregated loopback backend managed via `webmux config host`.
type HostEntry struct {
	ID       string
	Name     string
	URL      string
	Platform string
	Distro   string
	Token    string
}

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
	SetHost(ctx context.Context, host HostEntry) (changed bool, err error)
	RemoveHost(ctx context.Context, id string) (changed bool, err error)
}
