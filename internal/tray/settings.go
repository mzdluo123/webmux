// Package tray is the platform-independent core of the Windows tray: its
// settings, wsl.exe invocations, launch-mode selection, service supervisor,
// forwarding decisions and log writer. Windows APIs live in tray/winui.
package tray

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/statefile"
	"github.com/rainchan/webmux/internal/update"
)

// Mode is how WebMux runs inside WSL.
type Mode string

const (
	ModeAuto    Mode = "auto"
	ModeTray    Mode = "tray"
	ModeSystemd Mode = "systemd"
)

// Backend selects which WebMux server the tray manages as its primary entry.
type Backend string

const (
	BackendAuto    Backend = "auto"
	BackendWindows Backend = "windows"
	BackendWSL     Backend = "wsl"
)

// WSLHostMode controls whether a Windows-native primary tray also discovers
// and aggregates a WSL WebMux instance under [[hosts]].
type WSLHostMode string

const (
	WSLHostAuto WSLHostMode = "auto"
	WSLHostOn   WSLHostMode = "on"
	WSLHostOff  WSLHostMode = "off"
)

// Settings never holds the WebMux token.
type Settings struct {
	// Backend selects "auto" (Windows native when webmux.exe is available,
	// else WSL), "windows" (Windows native only), or "wsl" (legacy WSL primary).
	Backend Backend `json:"backend,omitempty"`
	// NativeWebmux is the Windows native webmux.exe path; empty defaults to
	// webmux.exe alongside webmux-tray.exe.
	NativeWebmux string `json:"nativeWebmux,omitempty"`
	// NativeConfig is the Windows native config.toml path; empty uses default.
	NativeConfig string `json:"nativeConfig,omitempty"`
	// NativeLogFile is the Windows native server log path; empty uses default.
	NativeLogFile string `json:"nativeLogFile,omitempty"`
	// WSLHost controls optional WSL companion management and automatic
	// [[hosts]] syncing when Backend resolves to Windows native.
	WSLHost WSLHostMode `json:"wslHost,omitempty"`
	// WSLHostListen overrides the companion WSL loopback listen address
	// (default 127.0.0.1:7682 when the default WSL port would collide).
	WSLHostListen string `json:"wslHostListen,omitempty"`
	// Distro is the target WSL distribution; empty means the default one.
	Distro string `json:"distro"`
	Mode   Mode   `json:"mode"`
	// Webmux is the executable inside WSL; "~/" is the WSL home directory.
	Webmux string `json:"webmux"`
	// Config is the WebMux configuration inside WSL; empty means default.
	Config string `json:"config"`
	// LogFile is the server log in tray-managed mode.
	LogFile string `json:"logFile"`
	// StartWebMux starts WebMux when the tray starts.
	StartWebMux bool `json:"startWebMux"`
	// AutoRestart restarts a tray-managed WebMux that exited unexpectedly.
	AutoRestart bool `json:"autoRestart"`
	// Forward lists the Windows addresses the user enabled forwarding on.
	Forward []string `json:"forward"`
	// AutoUpdate lets the tray install its own updates and upgrade an
	// older WSL webmux without asking; files lacking it mean true.
	AutoUpdate bool `json:"autoUpdate"`
	// LastVersion is the tray release that last ran, for the "已更新到"
	// notice after an update.
	LastVersion string `json:"lastVersion"`
	// UpdateAttempt is the release the self-update last started to
	// install; it stays until that release runs, so a tray the installer
	// restarted after a failure knows about it.
	UpdateAttempt UpdateAttempt `json:"updateAttempt,omitzero"`
	// UpdateChannel is "stable" or "dev"; files lacking it mean stable.
	// Read it with Channel.
	UpdateChannel update.Channel `json:"updateChannel"`
}

// UpdateAttempt is one start of the installer of a tray release.
type UpdateAttempt struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// IsZero reports that no attempt is recorded.
func (a UpdateAttempt) IsZero() bool { return a.Version == "" && a.At.IsZero() }

// Channel is the channel the tray's own update follows. An unrecognised
// value means stable; warn then says why, and the file keeps the value
// until the user picks a channel.
func (s Settings) Channel() (ch update.Channel, warn error) {
	if ch, ok := update.ParseChannel(string(s.UpdateChannel)); ok {
		return ch, nil
	}
	if s.UpdateChannel == "" {
		return update.ChannelStable, nil
	}
	return update.ChannelStable, fmt.Errorf("updateChannel %q is not stable or dev; using stable", s.UpdateChannel)
}

// ResolveBackend resolves "auto" (or empty) to Windows native when a native
// webmux.exe binary is available, otherwise falling back to WSL.
func (s Settings) ResolveBackend(hasNative bool) Backend {
	switch s.Backend {
	case BackendWindows:
		return BackendWindows
	case BackendWSL:
		return BackendWSL
	default:
		if hasNative {
			return BackendWindows
		}
		return BackendWSL
	}
}

// EffectiveWSLHost returns the WSL companion policy. The tray runs exactly
// one backend, so the companion is always off; a saved wslHost value is
// still validated and preserved for tray.json compatibility.
func (s Settings) EffectiveWSLHost() WSLHostMode {
	return WSLHostOff
}

func DefaultSettings() Settings {
	return Settings{
		Backend:       BackendAuto,
		WSLHost:       WSLHostAuto,
		Mode:          ModeAuto,
		Webmux:        "~/.local/bin/webmux",
		LogFile:       "~/.local/state/webmux/webmux.log",
		StartWebMux:   true,
		AutoRestart:   true,
		Forward:       []string{},
		AutoUpdate:    true,
		UpdateChannel: update.ChannelStable,
	}
}

// RecordVersion notes the running tray release in s. updated is version
// when the previous run was an older release, else "". failed is the
// recorded update attempt when it names a release newer than version: that
// install failed. An attempt at version or older is cleared. changed
// reports that s must be saved. Versions that are neither releases nor
// development builds of main are never recorded.
func RecordVersion(s Settings, version string) (next Settings, updated string, failed UpdateAttempt, changed bool) {
	if _, ok := update.ParseVersion(version); !ok {
		return s, "", UpdateAttempt{}, false
	}
	if s.LastVersion != version {
		if update.Newer(version, s.LastVersion) {
			updated = version
		}
		s.LastVersion = version
		changed = true
	}
	if !s.UpdateAttempt.IsZero() {
		if update.Newer(s.UpdateAttempt.Version, version) {
			failed = s.UpdateAttempt
		} else {
			s.UpdateAttempt = UpdateAttempt{}
			changed = true
		}
	}
	return s, updated, failed, changed
}

// Validate checks values the tray passes to WSL or Windows native as argv elements.
func (s Settings) Validate() error {
	switch s.Backend {
	case "", BackendAuto, BackendWindows, BackendWSL:
	default:
		return fmt.Errorf("backend must be auto, windows or wsl, not %q", s.Backend)
	}
	switch s.WSLHost {
	case "", WSLHostAuto, WSLHostOn, WSLHostOff:
	default:
		return fmt.Errorf("wslHost must be auto, on or off, not %q", s.WSLHost)
	}
	switch s.Mode {
	case ModeAuto, ModeTray, ModeSystemd:
	default:
		return fmt.Errorf("mode must be auto, tray or systemd, not %q", s.Mode)
	}
	if strings.TrimSpace(s.Webmux) == "" {
		return errors.New("webmux must name the executable inside WSL")
	}
	for name, value := range map[string]string{
		"distro": s.Distro, "webmux": s.Webmux, "config": s.Config, "logFile": s.LogFile,
		"nativeWebmux": s.NativeWebmux, "nativeConfig": s.NativeConfig, "nativeLogFile": s.NativeLogFile,
		"wslHostListen": s.WSLHostListen,
	} {
		if strings.ContainsRune(value, 0) {
			return fmt.Errorf("%s contains a NUL byte", name)
		}
	}
	if s.WSLHostListen != "" {
		host, port, err := net.SplitHostPort(strings.TrimSpace(s.WSLHostListen))
		portNum, portErr := strconv.Atoi(port)
		if err != nil || portErr != nil || portNum < 1 || portNum > 65535 {
			return fmt.Errorf("wslHostListen %q must be loopback host:port", s.WSLHostListen)
		}
		ip := net.ParseIP(host)
		if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("wslHostListen %q must bind a loopback address", s.WSLHostListen)
		}
	}
	for name, value := range map[string]string{"config": s.Config, "logFile": s.LogFile} {
		if value != "" && !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "~/") {
			return fmt.Errorf("%s must be an absolute WSL path or start with ~/", name)
		}
	}
	for name, value := range map[string]string{
		"nativeWebmux":  s.NativeWebmux,
		"nativeConfig":  s.NativeConfig,
		"nativeLogFile": s.NativeLogFile,
	} {
		if value != "" && !isAbsoluteNativePath(value) {
			return fmt.Errorf("%s must be an absolute path or start with ~/", name)
		}
	}
	if s.LogFile == "" {
		return errors.New("logFile must not be empty")
	}
	for _, address := range s.Forward {
		ip := net.ParseIP(address)
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
			return fmt.Errorf("forward address %q must be a specific non-loopback IP", address)
		}
	}
	return nil
}

func isAbsoluteNativePath(p string) bool {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) || strings.HasPrefix(p, `\\`) {
		return true
	}
	if len(p) >= 3 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return false
}

// LoadSettings returns defaults for a missing file. For an unreadable,
// malformed or invalid file it returns defaults and the error; the file is
// left untouched.
func LoadSettings(path string) (Settings, error) {
	s := DefaultSettings()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return DefaultSettings(), err
	}
	decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&s); err != nil {
		return DefaultSettings(), fmt.Errorf("parse %s: %w", path, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return DefaultSettings(), fmt.Errorf("parse %s: trailing data", path)
	}
	if s.Forward == nil {
		s.Forward = []string{}
	}
	if err := s.Validate(); err != nil {
		return DefaultSettings(), fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// SaveSettings atomically writes s, creating the directory when needed.
func SaveSettings(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return statefile.Write(path, append(data, '\n'), statefile.Options{TempPattern: ".tray-*.json"})
}
