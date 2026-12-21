package tray

import (
	"context"
	"errors"
	"fmt"
)

// checkInstalled upgrades the file before a possible start. A failed upgrade
// leaves the original probe authoritative so usable hosts still sync.
func (o WSLCompanionOptions) checkInstalled(ctx context.Context) error {
	build, err := o.WSL.Check(ctx)
	if !o.AutoUpgrade || o.WSL.Digests == nil {
		return err
	}
	if err != nil {
		if !errors.Is(err, ErrWebmuxTooOld) {
			return err
		}
	} else if !Classify(BuildInfo{Version: o.WSL.Version}, build).Older() {
		return nil
	}

	o.Logf("wsl companion: upgrading webmux %s to %s", build, o.WSL.Version)
	installCtx, cancel := context.WithTimeout(ctx, InstallTimeout)
	defer cancel()
	if installErr := o.WSL.Install(installCtx); installErr != nil {
		o.Logf("wsl companion: automatic upgrade failed: %v", installErr)
		if o.Notify != nil {
			o.Notify("WebMux", "自动升级 WSL 中的 webmux 失败："+installErr.Error())
		}
		return err
	}
	if o.Notify != nil {
		o.Notify("WebMux", "WSL 中的 webmux 已升级到 "+o.WSL.Version+"，正在运行的服务重启后生效")
	}
	return nil
}

// ErrCompanionSync distinguishes post-install failures from installer errors.
var ErrCompanionSync = errors.New("WSL 中的 webmux 已安装，协同主机同步失败")

// Install installs the release Linux server into WSL and syncs it.
func (c *WSLCompanion) Install(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	o, closed := c.options()
	if closed {
		return context.Canceled
	}
	if o.WSL == nil {
		return ErrNoWSL
	}
	if err := o.WSL.Install(ctx); err != nil {
		return err
	}
	snap := c.syncLocked(ctx, true)
	if !snap.Synced {
		if snap.Reason == "" {
			return ErrCompanionSync
		}
		return fmt.Errorf("%w：%s", ErrCompanionSync, snap.Reason)
	}
	return nil
}
