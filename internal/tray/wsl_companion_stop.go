package tray

import (
	"context"

	"github.com/rainchan/webmux/internal/contract"
)

// Companion sessions are absent from the primary server's stop confirmation.
// Leave the instance running unless the tray can confirm that it is idle.
func stopIdleCompanion(ctx context.Context, svc *WSLService) (bool, error) {
	status, err := svc.Status(ctx)
	if err != nil {
		return false, err
	}
	if status.State != contract.StateRunning || status.Launcher != contract.LauncherWindowsTray ||
		status.Sessions == nil || *status.Sessions != 0 {
		return false, nil
	}
	err = svc.Shutdown(ctx, false, false)
	return err == nil, err
}

// Stop retires an idle tray-started companion or explicitly stops it when forced.
func (c *WSLCompanion) Stop(ctx context.Context, force bool) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	started := c.startedHere
	o := c.o
	c.mu.Unlock()
	if o.WSL == nil || (!force && !started) {
		return nil
	}
	if force {
		if err := o.WSL.Shutdown(ctx, false, true); err != nil {
			return err
		}
	} else if stopped, err := stopIdleCompanion(ctx, o.WSL); !stopped {
		return err
	}
	c.mu.Lock()
	c.startedHere = false
	c.mu.Unlock()
	c.setSnapshot(WSLCompanionSnapshot{State: CompanionStopped, Distro: o.Distro})
	return nil
}
