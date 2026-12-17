//go:build windows

package traysys

import (
	"golang.org/x/sys/windows/registry"
)

const (
	personalizeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	dwmKey         = `Software\Microsoft\Windows\DWM`
)

// SystemTheme reads the current user's Windows light/dark theme and DWM accent
// color from HKCU without requiring elevation.
func SystemTheme() ThemePreference {
	var pref ThemePreference
	if k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil {
			pref.Dark = v == 0
		}
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, dwmKey, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue("AccentColor"); err == nil {
			pref.AccentRGB = ParseAccentABGR(uint32(v))
			pref.HasAccent = true
		}
		_ = k.Close()
	}
	return pref
}
