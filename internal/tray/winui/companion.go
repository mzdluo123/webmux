//go:build windows

package winui

import (
	"context"
	"errors"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/update"
)

func (a *App) ensureWSLCompanion() *tray.WSLCompanion {
	a.mu.Lock()
	if !a.svc.Current().IsNative() || a.o.NewWSLService == nil {
		a.mu.Unlock()
		return nil
	}
	settings := cloneSettings(a.settings)
	distro := settings.Distro
	if distro == "" {
		distro = defaultDistro(a.distros)
	}
	existing := a.companion
	var self *tray.WSLCompanion
	opts := tray.WSLCompanionOptions{
		WSL:            a.o.NewWSLService(settings),
		Primary:        a.svc.Current(),
		Mode:           settings.EffectiveWSLHost(),
		Distro:         distro,
		AutoStart:      settings.StartWebMux && settings.EffectiveWSLHost() != tray.WSLHostOff,
		AutoUpgrade:    settings.AutoUpdate && update.IsRelease(),
		Notify:         a.notifier.Show,
		ListenOverride: settings.WSLHostListen,
		Redact:         a.log.Redact,
		PrimaryListen: func() string {
			snap := a.snapshot()
			if snap.HasStatus && snap.Status.URLs.Local != "" {
				return snap.Status.URLs.Local
			}
			return ""
		},
		PrimaryRunning: func() bool {
			snap := a.snapshot()
			return snap.HasStatus && snap.Status.State == contract.StateRunning && snap.Status.Record
		},
		OnChange: func(snap tray.WSLCompanionSnapshot) {
			a.mu.Lock()
			if a.companion != self {
				a.mu.Unlock()
				return
			}
			a.compSnap = snap
			a.mu.Unlock()
			a.kickUI()
		},
		OnConfigChanged: a.onWSLHostConfigChanged,
		Logf:            a.log.Printf,
	}
	if existing == nil {
		existing = tray.NewWSLCompanion(opts)
		self = existing
		a.companion = existing
		a.compSnap = existing.Snapshot()
		a.mu.Unlock()
		return existing
	}
	self = existing
	a.mu.Unlock()
	existing.Configure(opts)
	return existing
}

func (a *App) syncWSLCompanion(startIfStopped bool) {
	comp := a.ensureWSLCompanion()
	if comp == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tray.InstallTimeout+75*time.Second)
		defer cancel()
		comp.Sync(ctx, startIfStopped)
	}()
}

func (a *App) markCompanionNoWSL() {
	comp := a.ensureWSLCompanion()
	if comp == nil {
		a.mu.Lock()
		a.compSnap = tray.WSLCompanionSnapshot{State: tray.CompanionNoWSL}
		a.mu.Unlock()
		a.kickUI()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		comp.MarkNoWSL(ctx)
	}()
}

func (a *App) stopAndClearCompanion() {
	a.mu.Lock()
	comp := a.companion
	a.companion = nil
	a.compSnap = tray.WSLCompanionSnapshot{}
	a.pendingHostRestart.Store(false)
	a.mu.Unlock()
	if comp != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = comp.Stop(ctx, false)
			comp.Close()
		}()
	}
}

func (a *App) installWSLCompanion() {
	comp := a.ensureWSLCompanion()
	if comp == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tray.InstallTimeout)
		defer cancel()
		if err := comp.Install(ctx); err != nil {
			if errors.Is(err, tray.ErrCompanionSync) {
				a.fail("WebMux", err)
			} else if !errors.Is(err, context.Canceled) {
				a.fail("安装 WSL 中的 webmux 失败", err)
			}
			return
		}
		a.notifier.Show("WebMux", "已安装并同步 WSL 中的 webmux")
	}()
}

func (a *App) onWSLHostConfigChanged() {
	sup := a.supervisor()
	if sup == nil {
		return
	}
	snap := sup.Snapshot()
	if snap.State == tray.StateStarting ||
		snap.State == tray.StateStopping ||
		snap.State == tray.StateRestarting ||
		(snap.State == tray.StateStopped && !snap.HasStatus) {
		a.pendingHostRestart.Store(true)
		return
	}
	a.applyPendingHostRestart(sup, snap)
}

func (a *App) clearCompanionRestartPending() {
	a.mu.Lock()
	comp := a.companion
	a.mu.Unlock()
	if comp != nil {
		comp.ClearRestartPending()
	}
}

func (a *App) applyPendingHostRestart(sup *tray.Supervisor, snap tray.Snapshot) {
	a.mu.Lock()
	compSnap := a.compSnap
	a.mu.Unlock()
	if snap.State == tray.StateFailed && snap.Actions().Start {
		if compSnap.State != tray.CompanionRunning || !compSnap.Synced {
			a.pendingHostRestart.Store(false)
			return
		}
		a.pendingHostRestart.Store(false)
		a.log.Printf("starting Windows native server after WSL companion synced on a non-colliding port")
		a.clearCompanionRestartPending()
		sup.Start()
		return
	}
	if !snap.Actions().Restart {
		return
	}
	a.pendingHostRestart.Store(false)
	if !compSnap.RestartPending {
		return
	}
	if snap.Sessions == 0 {
		a.log.Printf("restarting Windows native server to apply synced WSL host entry")
		a.clearCompanionRestartPending()
		sup.Restart()
		return
	}
	a.notifier.Show("WebMux", "已自动同步 WSL 主机配置，重启 Windows 主服务后生效")
}
