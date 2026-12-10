//go:build windows

package winui

import (
	"context"
	"time"

	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/update"
	"github.com/rainchan/webmux/internal/wslclient"
)

func (a *App) supervisor() *tray.Supervisor {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sup
}

func (a *App) attachSupervisor() {
	a.mu.Lock()
	if a.closing || a.sup != nil {
		a.mu.Unlock()
		return
	}
	settings := cloneSettings(a.settings)
	sup := tray.NewSupervisor(tray.Options{
		Service:     a.svc,
		Reach:       a.o.Reach,
		Settings:    settings,
		Publish:     func(tray.Snapshot) { a.kickUI() },
		Version:     a.o.Version,
		AutoUpgrade: update.IsRelease() && tray.BuiltinDigests() != nil,
		Notify:      a.notifier.Show,
		Logf:        a.log.Printf,
	})
	a.sup = sup
	a.mu.Unlock()
	a.kickUI()
}

// onWSLReady attaches the supervisor in WSL primary mode, or discovers and
// syncs the optional WSL companion when Windows native is primary.
func (a *App) onWSLReady(distros []wslclient.Distro) {
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return
	}
	a.distros = distros
	native := a.svc.Current().IsNative()
	a.mu.Unlock()

	if native {
		a.syncWSLCompanion(false)
		a.kickUI()
		return
	}
	a.attachSupervisor()
	a.probe(true)
	a.kickUI()
}

// probe refreshes the distribution list, the networking mode and the
// systemd detection in the background, at most every probeInterval unless
// forced.
func (a *App) probe(force bool) {
	a.mu.Lock()
	if a.sup == nil || a.probing || (!force && time.Since(a.lastProbe) < probeInterval) {
		a.mu.Unlock()
		return
	}
	a.probing = true
	a.lastProbe = time.Now()
	settings := a.settings
	native := a.svc.Current().IsNative()
	a.mu.Unlock()
	go func() {
		ctx := context.Background()
		distros, err := tray.Distros(ctx, a.o.Runner)
		if err != nil && !native {
			a.log.Printf("wsl.exe --list: %v", err)
		}
		var mode string
		var detection tray.Detection
		if !native {
			target := tray.TargetOf(settings)
			mode = tray.NetworkingMode(ctx, a.o.Runner, target)
			detectCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			detection = tray.DetectSystemd(detectCtx, a.o.Runner, target)
			cancel()
		}
		a.mu.Lock()
		a.probing = false
		if err == nil {
			a.distros = distros
		}
		if !native && a.settings.Distro == settings.Distro {
			a.netMode = mode
			a.detection, a.detected = detection, true
		}
		a.mu.Unlock()
		a.kickUI()
	}()
}
