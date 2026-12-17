//go:build windows

package winui

import (
	"golang.org/x/sys/windows"

	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/update"
)

func (a *App) latestModel() MenuModel {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.menuModel
}

// dispatchAction runs a menu action asynchronously so the Win32 UI message
// loop never blocks on dialogs, WSL commands, clipboard or network requests.
func (a *App) dispatchAction(action MenuActionID, arg string) {
	go a.runAction(action, arg)
}

func (a *App) runAction(action MenuActionID, arg string) {
	switch action {
	case ActionOpenLocal:
		a.openLocal()
	case ActionCopyLink:
		a.copyLink(arg)
	case ActionCopyToken:
		a.copyToken()
	case ActionToggleTunnel:
		a.toggleTunnel()
	case ActionOpenTunnelSettings:
		a.openTunnelSettings()
	case ActionToggleTailscale:
		a.toggleTailscale()
	case ActionOpenTailscaleSettings:
		a.openTailscaleSettings(arg)
	case ActionShowPushGuide:
		if arg != "" {
			messageBox(arg, windows.MB_OK|windows.MB_ICONINFORMATION)
		}
	case ActionToggleLAN:
		a.toggleLANAccess()
	case ActionLANFirewall:
		a.handleLANFirewallAction()
	case ActionStart:
		if sup := a.supervisor(); sup != nil {
			sup.Start()
		}
	case ActionStop:
		a.stopWebMux()
	case ActionRestart:
		a.restartWebMux()
	case ActionInstallWSL:
		a.installWebmux()
	case ActionUpdateTray:
		a.updateTray()
	case ActionOpenServiceLog:
		a.openServiceLog()
	case ActionOpenTrayLog:
		if err := a.o.OpenInNotepad(a.log.Path()); err != nil {
			a.fail("无法打开托盘日志", err)
		}
	case ActionOpenConfig:
		a.openConfig()
	case ActionInitConfig:
		a.initConfig()
	case ActionSetBackend:
		a.changeSettings(func(s *tray.Settings) { s.Backend = tray.Backend(arg) })
	case ActionSetWSLHost:
		a.changeSettings(func(s *tray.Settings) { s.WSLHost = tray.WSLHostMode(arg) })
	case ActionSyncWSLCompanion:
		a.syncWSLCompanion(true)
	case ActionInstallWSLCompanion:
		a.installWSLCompanion()
	case ActionSetDistro:
		a.changeSettings(func(s *tray.Settings) { s.Distro = arg })
	case ActionSetMode:
		a.changeSettings(func(s *tray.Settings) { s.Mode = tray.Mode(arg) })
	case ActionEditSettings:
		a.editSettings()
	case ActionToggleAutostart:
		a.toggleAutostart()
	case ActionToggleAutoUpdate:
		a.changeSettings(func(s *tray.Settings) { s.AutoUpdate = !s.AutoUpdate })
	case ActionSetChannel:
		if ch, ok := update.ParseChannel(arg); ok {
			a.updater.SelectChannel(ch)
		}
	case ActionCheckUpdate:
		a.updater.Check()
	case ActionQuit:
		a.quit()
	}
}
