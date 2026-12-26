package tray

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

// NativeService implements ManagedService for a Windows-native webmux.exe
// running directly on the Windows host without requiring WSL.
type NativeService struct {
	Runner     Runner
	Executable string
	Config     string
	LogFile    string
	Dial       func() localclient.Dialer
	Logf       func(format string, args ...any)

	clients localClientHolder
}

func (s *NativeService) local() *localclient.Client {
	return s.clients.get(s.Dial)
}

func (s *NativeService) Close() {
	s.clients.close()
}

func (s *NativeService) IsNative() bool { return true }

func (s *NativeService) TargetKey() string {
	return "windows|" + s.Executable + "|" + s.Config + "|" + s.LogFile
}

func (s *NativeService) WSLTarget() (Target, bool) { return Target{}, false }

func (s *NativeService) argv(args ...string) []string {
	out := make([]string, 0, len(args)+3)
	out = append(out, s.Executable)
	out = append(out, args...)
	if s.Config != "" {
		out = append(out, "--config", s.Config)
	}
	return out
}

func (s *NativeService) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

func (s *NativeService) run(ctx context.Context, argv []string, timeout time.Duration) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return s.Runner.Run(ctx, argv, nil)
}

func (s *NativeService) Check(ctx context.Context) (BuildInfo, error) {
	if strings.TrimSpace(s.Executable) == "" {
		return BuildInfo{}, fmt.Errorf("%w (webmux.exe)", ErrWebmuxMissing)
	}
	info, err := os.Stat(s.Executable)
	if err != nil || !info.Mode().IsRegular() {
		return BuildInfo{}, fmt.Errorf("%w %s", ErrWebmuxMissing, s.Executable)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := s.Runner.Run(ctx, []string{s.Executable, "-h"}, nil)
	if err != nil {
		return BuildInfo{}, fmt.Errorf("%w %s: %v", ErrWebmuxMissing, s.Executable, err)
	}
	if !strings.Contains(string(res.Stderr)+string(res.Stdout), "-log-file") {
		return BuildInfo{}, ErrWebmuxTooOld
	}
	res, err = s.Runner.Run(ctx, []string{s.Executable, "version", "--json"}, nil)
	if err != nil || res.Code != 0 {
		return BuildInfo{Contract: 1}, nil
	}
	return ParseBuildInfo(string(res.Stdout)), nil
}

// Detect returns an empty Detection because native Windows runs directly in
// tray-managed mode without systemd.
func (s *NativeService) Detect(context.Context) Detection {
	return Detection{}
}

func (s *NativeService) Status(ctx context.Context) (contract.StatusV1, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	var raw json.RawMessage
	err := s.local().Do(requestCtx, http.MethodGet, contract.PathStatus, nil, &raw)
	cancel()
	if err == nil {
		status, err := decodeStatus(raw)
		if errors.Is(err, errNoContract) {
			return contract.StatusV1{}, fmt.Errorf("local status: %w", err)
		}
		if err == nil && status.State == contract.StateRunning {
			status = applyCapabilityStatus(ctx, s.local(), status)
		}
		return status, err
	}
	if !errors.Is(err, localclient.ErrNotRunning) {
		return contract.StatusV1{}, err
	}
	res, err := s.run(ctx, s.argv("status", "--json"), 10*time.Second)
	if err != nil {
		return contract.StatusV1{}, err
	}
	status, err := decodeStatus(res.Stdout)
	if errors.Is(err, errNoContract) {
		return contract.StatusV1{}, fmt.Errorf("%w: status --json: %s", ErrWebmuxTooOld, strings.TrimSpace(string(res.Stderr)))
	}
	if err == nil && status.State == contract.StateRunning {
		status = applyCapabilityStatus(ctx, s.local(), status)
	}
	return status, err
}

func (s *NativeService) Watch(ctx context.Context, sessions func(SessionCounts)) error {
	return watchSessions(ctx, s.local(), sessions)
}

func (s *NativeService) StartTray(ctx context.Context) (Process, error) {
	s.removeLegacyWSLHost(ctx)
	if s.LogFile != "" {
		_ = os.MkdirAll(filepath.Dir(s.LogFile), 0o700)
	}
	args := []string{"serve"}
	if s.LogFile != "" {
		args = append(args, "--log-file", s.LogFile)
	}
	return s.Runner.Start(s.argv(args...), []string{"WEBMUX_LAUNCHER=windows-tray"})
}

func (s *NativeService) Shutdown(ctx context.Context, force, killSessions bool) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := s.local().ShutdownWithOptions(ctx, contract.ShutdownRequest{
		Force:        force,
		KillSessions: killSessions,
	})
	if err == nil {
		s.clients.reset()
	}
	return err
}

func (s *NativeService) ForceStop(ctx context.Context, killSessions bool) (contract.StopV1, error) {
	args := []string{"stop", "--json", "--timeout", "5s"}
	if killSessions {
		args = append(args, "--kill-sessions")
	}
	res, err := s.run(ctx, s.argv(args...), 30*time.Second)
	if err != nil {
		return contract.StopV1{}, err
	}
	if killSessions && res.Code == contract.ExitUsage {
		res, err = s.run(ctx, s.argv("stop", "--json", "--timeout", "5s"), 30*time.Second)
		if err != nil {
			return contract.StopV1{}, err
		}
	}
	var stop contract.StopV1
	if err := json.Unmarshal(res.Stdout, &stop); err != nil {
		return contract.StopV1{}, fmt.Errorf("webmux stop: exit %d: %s", res.Code, strings.TrimSpace(string(res.Stderr)))
	}
	if res.Code != 0 {
		return stop, fmt.Errorf("webmux stop: %s", stop.Message)
	}
	s.clients.reset()
	return stop, nil
}

func (s *NativeService) Systemctl(context.Context, string) error {
	return ErrSystemdUnavailable
}

func (s *NativeService) UnitFailed(context.Context) bool { return false }

func (s *NativeService) Keepalive(bool) error { return nil }

func (s *NativeService) Token(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.local().Token(ctx)
}

func (s *NativeService) ConfigInit(ctx context.Context) error {
	res, err := s.run(ctx, s.argv("config", "init"), 30*time.Second)
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("webmux config init: %s", strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}

func (s *NativeService) ConfigListen(ctx context.Context, listen string) error {
	res, err := s.run(ctx, s.argv("config", "listen", "--listen", listen), 30*time.Second)
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("webmux config listen: %s", strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}

func (s *NativeService) Install(context.Context) error { return nil }

func (s *NativeService) SetTunnel(ctx context.Context, enabled bool) (contract.TunnelStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.local().SetTunnel(ctx, enabled)
}

func (s *NativeService) Tailscale(ctx context.Context) (contract.TailscaleStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.local().Tailscale(ctx, true)
}

func (s *NativeService) SetTailscale(ctx context.Context, update contract.TailscaleSettingsUpdate) (contract.TailscaleStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.local().SetTailscale(ctx, update)
}

// legacyWSLHostID is the [[hosts]] entry the removed WSL companion wrote into
// the native config.toml, together with the WSL instance's token.
const legacyWSLHostID = "wsl"

// removeLegacyWSLHost drops the WSL companion's [[hosts]] entry before the
// native server starts, so it no longer aggregates a separately configured
// WSL instance. A failure is logged and the start proceeds.
func (s *NativeService) removeLegacyWSLHost(ctx context.Context) {
	res, err := s.run(ctx, s.argv("config", "host", "remove", "--id", legacyWSLHostID), 30*time.Second)
	switch {
	case err != nil:
		s.logf("remove legacy WSL host entry: %v", err)
	case res.Code != 0:
		s.logf("remove legacy WSL host entry: %s", strings.TrimSpace(string(res.Stderr)))
	case strings.TrimSpace(string(res.Stdout)) == "changed":
		s.logf("removed legacy WSL companion [[hosts]] entry %q from the native config", legacyWSLHostID)
	}
}
