//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/update"
)

func readWinSetupTray(configPath string) ([]winINIPair, error) {
	if _, err := os.Stat(configPath); err != nil {
		return nil, fmt.Errorf("load tray settings: %w", err)
	}
	s, err := tray.LoadSettings(configPath)
	if err != nil {
		return nil, err
	}
	backend := string(s.Backend)
	if backend == "" {
		backend = string(tray.BackendAuto)
	}
	mode := string(s.Mode)
	if mode == "" {
		mode = "auto"
	}
	ch := string(s.UpdateChannel)
	if ch == "" {
		ch = string(update.ChannelStable)
	}
	return []winINIPair{
		{"Backend", backend},
		{"StartWebMux", formatBoolINI(s.StartWebMux)},
		{"AutoRestart", formatBoolINI(s.AutoRestart)},
		{"AutoUpdate", formatBoolINI(s.AutoUpdate)},
		{"UpdateChannel", ch},
		{"Forward", strings.Join(s.Forward, ",")},
		{"NativeWebmux", s.NativeWebmux},
		{"NativeConfig", s.NativeConfig},
		{"NativeLogFile", s.NativeLogFile},
		{"Distro", s.Distro},
		{"WSLMode", mode},
		{"WSLWebmux", s.Webmux},
		{"WSLConfig", s.Config},
		{"WSLLogFile", s.LogFile},
	}, nil
}

func writeWinSetupTray(vals winINIValues, outPath string) error {
	s, err := tray.LoadSettings(outPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// If an existing tray.json is malformed, allow clean overwrite from defaults.
		s = tray.DefaultSettings()
	}
	if vals.has("Backend") {
		if b := strings.ToLower(strings.TrimSpace(vals.get("Backend"))); b != "" {
			s.Backend = tray.Backend(b)
		} else {
			s.Backend = tray.BackendAuto
		}
	}
	if b, ok, err := vals.boolVal("StartWebMux"); err != nil {
		return err
	} else if ok {
		s.StartWebMux = b
	}
	if b, ok, err := vals.boolVal("AutoRestart"); err != nil {
		return err
	} else if ok {
		s.AutoRestart = b
	}
	if b, ok, err := vals.boolVal("AutoUpdate"); err != nil {
		return err
	} else if ok {
		s.AutoUpdate = b
	}
	if vals.has("UpdateChannel") {
		ch := strings.ToLower(strings.TrimSpace(vals.get("UpdateChannel")))
		switch update.Channel(ch) {
		case "":
			s.UpdateChannel = update.ChannelStable
		case update.ChannelStable, update.ChannelDev:
			s.UpdateChannel = update.Channel(ch)
		default:
			return fmt.Errorf("updateChannel must be stable or dev, got %q", ch)
		}
	}
	if vals.has("Forward") {
		s.Forward = splitCommaINI(vals.get("Forward"))
	}
	if vals.has("NativeWebmux") {
		s.NativeWebmux = strings.TrimSpace(vals.get("NativeWebmux"))
	}
	if vals.has("NativeConfig") {
		s.NativeConfig = strings.TrimSpace(vals.get("NativeConfig"))
	}
	if vals.has("NativeLogFile") {
		s.NativeLogFile = strings.TrimSpace(vals.get("NativeLogFile"))
	}
	if vals.has("Distro") {
		s.Distro = strings.TrimSpace(vals.get("Distro"))
	}
	if vals.has("WSLMode") {
		switch m := strings.ToLower(strings.TrimSpace(vals.get("WSLMode"))); m {
		case "", "auto":
			s.Mode = tray.ModeAuto
		default:
			s.Mode = tray.Mode(m)
		}
	}
	if vals.has("WSLWebmux") {
		if w := strings.TrimSpace(vals.get("WSLWebmux")); w != "" {
			s.Webmux = w
		}
	}
	if vals.has("WSLConfig") {
		s.Config = strings.TrimSpace(vals.get("WSLConfig"))
	}
	if vals.has("WSLLogFile") {
		if l := strings.TrimSpace(vals.get("WSLLogFile")); l != "" {
			s.LogFile = l
		}
	}
	return tray.SaveSettings(outPath, s)
}
