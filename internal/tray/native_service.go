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

func (s *NativeService) StartTray(context.Context) (Process, error) {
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

// SetHost atomically updates one [[hosts]] entry in the native server's
// config.toml, passing any downstream token via stdin so it never enters argv.
func (s *NativeService) SetHost(ctx context.Context, host HostEntry) (bool, error) {
	args := []string{"config", "host", "set", "--id", host.ID, "--url", host.URL}
	if host.Name != "" {
		args = append(args, "--name", host.Name)
	}
	if host.Platform != "" {
		args = append(args, "--platform", host.Platform)
	}
	if host.Distro != "" {
		args = append(args, "--distro", host.Distro)
	}
	var stdin *strings.Reader
	if host.Token != "" {
		args = append(args, "--token-stdin")
		stdin = strings.NewReader(host.Token)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var (
		res Result
		err error
	)
	if stdin != nil {
		sr, ok := s.Runner.(StdinRunner)
		if !ok {
			return false, errors.New("runner does not support stdin for host token")
		}
		res, err = sr.RunWithStdin(ctx, s.argv(args...), nil, stdin)
	} else {
		res, err = s.Runner.Run(ctx, s.argv(args...), nil)
	}
	if err != nil {
		return false, err
	}
	if res.Code != 0 {
		return false, fmt.Errorf("webmux config host set: %s", strings.TrimSpace(string(res.Stderr)))
	}
	return strings.TrimSpace(string(res.Stdout)) == "changed", nil
}

// RemoveHost removes one [[hosts]] entry from the native server's config.toml.
func (s *NativeService) RemoveHost(ctx context.Context, id string) (bool, error) {
	res, err := s.run(ctx, s.argv("config", "host", "remove", "--id", id), 30*time.Second)
	if err != nil {
		return false, err
	}
	if res.Code != 0 {
		return false, fmt.Errorf("webmux config host remove: %s", strings.TrimSpace(string(res.Stderr)))
	}
	return strings.TrimSpace(string(res.Stdout)) == "changed", nil
}
