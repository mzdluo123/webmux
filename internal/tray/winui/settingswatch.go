//go:build windows

package winui

import (
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/tray"
)

// fileStamp detects settings file changes.
type fileStamp struct {
	exists bool
	mod    time.Time
	size   int64
}

func statFile(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{exists: true, mod: info.ModTime(), size: info.Size()}
}

// watchSettings reloads tray.json when it changes. An invalid file keeps
// the tray running with defaults and is never rewritten until a menu
// action saves settings.
func (a *App) watchSettings() {
	ticker := time.NewTicker(settingsPoll)
	defer ticker.Stop()
	for {
		select {
		case <-a.done:
			return
		case <-ticker.C:
		}
		stamp := statFile(a.o.SettingsPath)
		a.mu.Lock()
		changed := stamp != a.stamp
		a.stamp = stamp
		a.mu.Unlock()
		if !changed {
			continue
		}
		settings, err := tray.LoadSettings(a.o.SettingsPath)
		a.mu.Lock()
		if err != nil {
			a.log.Printf("tray settings: %v", err)
			a.settingsWarn = invalidSetting
		} else {
			a.settingsWarn = ""
		}
		if _, warn := settings.Channel(); warn != nil {
			a.log.Printf("tray settings: %v", warn)
		}
		before, _ := a.settings.Channel()
		a.mu.Unlock()
		a.log.Printf("tray settings reloaded")
		a.apply(settings, true)
		if after, _ := a.channel(); after != before {
			a.updater.ChannelChanged()
		}
		a.kickUI()
	}
}

func cloneSettings(s tray.Settings) tray.Settings {
	s.Forward = slices.Clone(s.Forward)
	if s.Forward == nil {
		s.Forward = []string{}
	}
	return s
}

// apply makes next the effective settings. A distribution or mode change
// that stops a managed running instance needs confirmation when sessions
// exist; declining from the menu cancels, declining a file change keeps
// the current distribution and mode. It reports whether next applied.
func (a *App) apply(next tray.Settings, fromFile bool) bool {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	a.mu.Lock()
	old := cloneSettings(a.settings)
	a.mu.Unlock()
	next = cloneSettings(next)
	if reflect.DeepEqual(old, next) {
		return true
	}
	sup := a.supervisor()
	snap := a.snapshot()
	chg := a.svc.ClassifyChange(old, next)
	oldNative := old.ResolveBackend(a.o.NativeAvailable || old.NativeWebmux != "") == tray.BackendWindows
	nextNative := next.ResolveBackend(a.o.NativeAvailable || next.NativeWebmux != "") == tray.BackendWindows
	if sup != nil && chg.NeedsStop() && snap.Actions().Stop {
		prefix := "切换启动方式需要停止 WebMux，"
		switch {
		case chg.BackendChanged:
			prefix = "切换运行后端需要停止 WebMux，"
		case chg.NativePaths:
			prefix = "修改本地服务路径需要停止 WebMux，"
		case chg.DistroChanged:
			prefix = "切换发行版需要停止 WebMux，"
		}
		if !confirmStop(prefix, snap) {
			if !fromFile {
				return false
			}
			a.log.Printf("kept backend, target paths, distribution and mode: the user declined to stop WebMux")
			next.Backend, next.Distro, next.Mode = old.Backend, old.Distro, old.Mode
			next.NativeWebmux, next.NativeConfig, next.NativeLogFile = old.NativeWebmux, old.NativeConfig, old.NativeLogFile
			nextNative = oldNative
			chg = a.svc.ClassifyChange(old, next)
		}
	}
	a.mu.Lock()
	a.settings = next
	if chg.DistroChanged || chg.BackendChanged {
		a.netMode, a.detected = "", false
	}
	sup = a.sup
	a.mu.Unlock()
	if sup != nil {
		now := (chg.NeedsRefresh() && !snap.Actions().Stop) || idle(snap)
		a.svc.Retarget(next, now)
		sup.SetSettings(next)
	} else {
		a.svc.Retarget(next, true)
		if nextNative {
			a.attachSupervisor()
		}
	}
	if nextNative && a.svc.Current().IsNative() && (chg.BackendChanged || chg.NativePaths ||
		old.WSLHost != next.WSLHost || old.Distro != next.Distro || old.WSLHostListen != next.WSLHostListen ||
		(!old.AutoUpdate && next.AutoUpdate)) {
		a.syncWSLCompanion(false)
	}
	if !nextNative && chg.BackendChanged {
		a.stopAndClearCompanion()
	}
	if !nextNative && (chg.DistroChanged || chg.BackendChanged) {
		a.probe(true)
	}
	a.kickUI()
	return true
}

// changeSettings applies a menu change and saves it.
func (a *App) changeSettings(edit func(*tray.Settings)) {
	a.mu.Lock()
	next := cloneSettings(a.settings)
	a.mu.Unlock()
	edit(&next)
	if !a.apply(next, false) {
		return
	}
	if err := tray.SaveSettings(a.o.SettingsPath, next); err != nil {
		a.log.Printf("save tray settings: %v", err)
		a.notifier.Show("保存托盘设置失败", err.Error())
		return
	}
	a.mu.Lock()
	a.stamp = statFile(a.o.SettingsPath)
	a.settingsWarn = ""
	a.mu.Unlock()
	a.kickUI()
}
