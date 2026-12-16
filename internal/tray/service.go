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
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/fetch"
	"github.com/rainchan/webmux/internal/localclient"
	"github.com/rainchan/webmux/internal/wslclient"
)

var (
	// ErrWebmuxMissing means the configured webmux path does not exist in WSL.
	ErrWebmuxMissing = errors.New("找不到 webmux")
	// ErrWebmuxTooOld means webmux lacks the local API, bridge and status v1.
	ErrWebmuxTooOld = errors.New("WSL 中的 webmux 版本过旧，请升级")
	// ErrNoWSL means wsl.exe or any distribution is unavailable.
	ErrNoWSL = errors.New("未检测到 WSL 发行版")
)

// Service is everything the supervisor does inside WSL.
type Service interface {
	// Check verifies that webmux exists and supports the local API, and
	// returns its build (an empty version when it does not report one).
	Check(ctx context.Context) (BuildInfo, error)
	Detect(ctx context.Context) Detection
	// Status uses the local API, falling back to `webmux status --json`
	// when the bridge reports that WebMux is not running. A contract the
	// tray does not speak is a *ContractError on both paths.
	Status(ctx context.Context) (contract.StatusV1, error)
	// Watch follows /ws/sessions, reporting the classified session counts,
	// until the subscription ends.
	Watch(ctx context.Context, sessions func(SessionCounts)) error
	StartTray(ctx context.Context) (Process, error)
	Shutdown(ctx context.Context, force, killSessions bool) error
	ForceStop(ctx context.Context, killSessions bool) (contract.StopV1, error)
	Systemctl(ctx context.Context, action string) error
	UnitFailed(ctx context.Context) bool
	Keepalive(on bool) error
	// Token reads the token for one browser launch or clipboard copy; callers discard it.
	Token(ctx context.Context) (string, error)
	ConfigInit(ctx context.Context) error
	ConfigListen(ctx context.Context, listen string) error
	// Install puts the release server matching the tray into WSL.
	Install(ctx context.Context) error
	// SetTunnel starts or stops the running server's Cloudflare Tunnel.
	SetTunnel(ctx context.Context, enabled bool) (contract.TunnelStatus, error)
}

// WSLService implements Service with wsl.exe through a Runner and the
// local API through a bridge dialer.
type WSLService struct {
	Runner  Runner
	Target  Target
	LogFile string
	// ListenOverride passes --listen to StartTray when running as a companion
	// host beside Windows native webmux.exe.
	ListenOverride string
	// Environ is the tray's environment, used to extend WSLENV.
	Environ []string
	// Dial builds the bridge dialer for a target.
	Dial      func(Target) localclient.Dialer
	KeepAlive *Keepalive
	// Version is the tray version; Install fetches the same release.
	Version string
	// DownloadDir keeps verified server downloads on the Windows side.
	DownloadDir string
	// Digests are the release server digests; nil disables Install.
	Digests map[string]string
	Logf    func(format string, args ...any)

	clients localClientHolder
}

func (s *WSLService) local() *localclient.Client {
	return s.clients.get(func() localclient.Dialer { return s.Dial(s.Target) })
}

// Close drops idle and active bridge connections.
func (s *WSLService) Close() {
	s.clients.close()
}

func (s *WSLService) run(ctx context.Context, inv Invocation, timeout time.Duration) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return s.Runner.Run(ctx, inv.Argv, inv.Env)
}

// execFailure recognizes wsl.exe failing to execute the program.
func execFailure(res Result) bool {
	text := strings.ToLower(wslclient.DecodeOutput(res.Stderr) + wslclient.DecodeOutput(res.Stdout))
	return res.Code != 0 && (strings.Contains(text, "no such file") || strings.Contains(text, "execvpe") || strings.Contains(text, "permission denied"))
}

// Check runs within one 30 s deadline: the flag probe, then `version --json`.
func (s *WSLService) Check(ctx context.Context) (BuildInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	probe := s.Target.Probe()
	res, err := s.Runner.Run(ctx, probe.Argv, probe.Env)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return BuildInfo{}, fmt.Errorf("wsl probe: %w", err)
		}
		return BuildInfo{}, fmt.Errorf("%w: %w", ErrNoWSL, err)
	}
	if execFailure(res) {
		return BuildInfo{}, fmt.Errorf("%w %s", ErrWebmuxMissing, s.Target.Webmux)
	}
	if !strings.Contains(wslclient.DecodeOutput(res.Stderr)+wslclient.DecodeOutput(res.Stdout), "-log-file") {
		return BuildInfo{}, ErrWebmuxTooOld
	}
	// Only now is `version` known not to start a server.
	version := s.Target.Version()
	res, err = s.Runner.Run(ctx, version.Argv, version.Env)
	if err != nil || res.Code != 0 {
		return BuildInfo{Contract: 1}, nil
	}
	return ParseBuildInfo(wslclient.DecodeOutput(res.Stdout)), nil
}

func (s *WSLService) Detect(ctx context.Context) Detection {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return DetectSystemd(ctx, s.Runner, s.Target)
}

func (s *WSLService) Status(ctx context.Context) (contract.StatusV1, error) {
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
			status = s.capabilityStatus(ctx, status)
		}
		return status, err
	}
	if !errors.Is(err, localclient.ErrNotRunning) {
		return contract.StatusV1{}, err
	}
	res, err := s.run(ctx, s.Target.Status(), 10*time.Second)
	if err != nil {
		return contract.StatusV1{}, err
	}
	if execFailure(res) {
		return contract.StatusV1{}, fmt.Errorf("%w %s", ErrWebmuxMissing, s.Target.Webmux)
	}
	status, err := decodeStatus(res.Stdout)
	if errors.Is(err, errNoContract) {
		return contract.StatusV1{}, fmt.Errorf("%w: status --json: %s", ErrWebmuxTooOld, strings.TrimSpace(wslclient.DecodeOutput(res.Stderr)))
	}
	if err == nil && status.State == contract.StateRunning {
		status = s.capabilityStatus(ctx, status)
	}
	return status, err
}

// capabilityStatus hides optional controls when discovery fails, without making
// the PTY instance look unhealthy. Core Relay links require a matching
// ready status from the host, independently of optional capability discovery.
func (s *WSLService) capabilityStatus(ctx context.Context, status contract.StatusV1) contract.StatusV1 {
	return applyCapabilityStatus(ctx, s.local(), status)
}

func applyCapabilityStatus(ctx context.Context, cli *localclient.Client, status contract.StatusV1) contract.StatusV1 {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	snapshot, err := cli.Capabilities(ctx)
	available := func(id string) bool {
		return err == nil && localclient.CapabilityAvailable(snapshot, id)
	}
	if !available("cloudflare.manage") {
		status.Tunnel = nil
	}
	if !available("tailscale.manage") {
		status.Tailscale = nil
	}
	// Push is diagnostic-only: selected providers retain configuration and
	// storage-recovery hints even when delivery is unavailable. The access
	// providers above expose mutation controls, so keep their availability gate.
	if err != nil || !localclient.FeatureEnabled(snapshot, "notifications") {
		status.Push = nil
	}
	access := make([]contract.AccessLink, 0, len(status.URLs.Access))
	for _, item := range status.URLs.Access {
		switch item.Provider {
		case "cloudflare":
			if !available("cloudflare.manage") {
				continue
			}
		case "tailscale":
			if !available("tailscale.manage") {
				continue
			}
		case "relay":
			relay := status.Relay
			if relay == nil || !relay.ControlReady || !relay.DataReady || !item.Public || item.URL == "" || item.URL != relay.PublicURL {
				continue
			}
		default:
			continue
		}
		access = append(access, item)
	}
	status.URLs.Access = access
	return status
}

func (s *WSLService) Watch(ctx context.Context, sessions func(SessionCounts)) error {
	return watchSessions(ctx, s.local(), sessions)
}

func watchSessions(ctx context.Context, cli *localclient.Client, sessions func(SessionCounts)) error {
	conn, err := cli.DialWebSocket(ctx, "/ws/sessions")
	if err != nil {
		return err
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(16 << 20)
	items := map[string]contract.SessionInfo{}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var event contract.SessionEvent
		if json.Unmarshal(data, &event) != nil {
			continue
		}
		switch event.Type {
		case "snapshot":
			items = make(map[string]contract.SessionInfo, len(event.Sessions))
			for _, item := range event.Sessions {
				items[item.ID] = item
			}
		case "created", "updated":
			if event.Session == nil {
				continue
			}
			items[event.Session.ID] = *event.Session
		case "removed":
			delete(items, event.ID)
		default:
			continue
		}
		sessions(SummarizeSessions(items))
	}
}

func (s *WSLService) StartTray(context.Context) (Process, error) {
	return s.StartTrayWithListen(s.ListenOverride)
}

// StartTrayWithListen starts WSL webmux with an explicit listen override
// without mutating shared WSLService fields.
func (s *WSLService) StartTrayWithListen(listen string) (Process, error) {
	inv := s.Target.ServeListen(s.LogFile, listen, s.Environ)
	return s.Runner.Start(inv.Argv, inv.Env)
}

func (s *WSLService) Shutdown(ctx context.Context, force, killSessions bool) error {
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

func (s *WSLService) ForceStop(ctx context.Context, killSessions bool) (contract.StopV1, error) {
	res, err := s.run(ctx, s.Target.ForceStop(killSessions), 30*time.Second)
	if err != nil {
		return contract.StopV1{}, err
	}
	if killSessions && res.Code == contract.ExitUsage {
		// Older webmux binaries inside WSL do not recognize --kill-sessions.
		res, err = s.run(ctx, s.Target.ForceStop(false), 30*time.Second)
		if err != nil {
			return contract.StopV1{}, err
		}
	}
	var stop contract.StopV1
	if err := json.Unmarshal(res.Stdout, &stop); err != nil {
		return contract.StopV1{}, fmt.Errorf("webmux stop: exit %d: %s", res.Code, strings.TrimSpace(wslclient.DecodeOutput(res.Stderr)))
	}
	if res.Code != 0 {
		return stop, fmt.Errorf("webmux stop: %s", stop.Message)
	}
	s.clients.reset()
	return stop, nil
}

func (s *WSLService) Systemctl(ctx context.Context, action string) error {
	res, err := s.run(ctx, s.Target.Systemctl(action), 60*time.Second)
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("systemctl --user %s webmux.service: exit %d: %s", action, res.Code, strings.TrimSpace(wslclient.DecodeOutput(res.Stderr)))
	}
	if action == "stop" || action == "restart" {
		s.clients.reset()
	}
	return nil
}

func (s *WSLService) UnitFailed(ctx context.Context) bool {
	res, err := s.run(ctx, s.Target.UnitFailed(), 10*time.Second)
	return err == nil && res.Code == 0
}

func (s *WSLService) Keepalive(on bool) error {
	if s.KeepAlive == nil {
		return nil
	}
	if on {
		return s.KeepAlive.Ensure(s.Target)
	}
	return s.KeepAlive.Stop()
}

func (s *WSLService) Token(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.local().Token(ctx)
}

func (s *WSLService) ConfigInit(ctx context.Context) error {
	res, err := s.run(ctx, s.Target.ConfigInit(), 30*time.Second)
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("webmux config init: %s", strings.TrimSpace(wslclient.DecodeOutput(res.Stderr)))
	}
	return nil
}

func (s *WSLService) ConfigListen(ctx context.Context, listen string) error {
	res, err := s.run(ctx, s.Target.ConfigListen(listen), 30*time.Second)
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("webmux config listen: %s", strings.TrimSpace(wslclient.DecodeOutput(res.Stderr)))
	}
	return nil
}

func (s *WSLService) Install(ctx context.Context) error {
	return Installer{
		Runner:     s.Runner,
		Target:     s.Target,
		Version:    s.Version,
		Dir:        s.DownloadDir,
		Digests:    s.Digests,
		Downloader: fetch.Downloader{Name: "webmux"},
		Logf:       s.Logf,
	}.Install(ctx)
}

func (s *WSLService) SetTunnel(ctx context.Context, enabled bool) (contract.TunnelStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.local().SetTunnel(ctx, enabled)
}

// Tailscale reads the running server's Tailscale view with fresh detection.
func (s *WSLService) Tailscale(ctx context.Context) (contract.TailscaleStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.local().Tailscale(ctx, true)
}

// SetTailscale saves and applies Tailscale settings on the running server.
func (s *WSLService) SetTailscale(ctx context.Context, update contract.TailscaleSettingsUpdate) (contract.TailscaleStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.local().SetTailscale(ctx, update)
}

func (s *WSLService) IsNative() bool { return false }

func (s *WSLService) TargetKey() string {
	return "wsl|" + s.Target.Distro + "|" + s.Target.Webmux + "|" + s.Target.Config + "|" + s.LogFile + "|" + s.ListenOverride
}

func (s *WSLService) WSLTarget() (Target, bool) { return s.Target, true }

func (s *WSLService) SetHost(context.Context, HostEntry) (bool, error) { return false, nil }

func (s *WSLService) RemoveHost(context.Context, string) (bool, error) { return false, nil }

// Keepalive keeps a distribution with a systemd-managed WebMux alive through
// a detached `sleep infinity` that survives the tray. Its PID and creation
// identity are stored so a restarted tray can find and end it.
type Keepalive struct {
	Runner Runner
	// Path stores {"pid", "identity"}.
	Path string
	// Identify returns a value that changes when a PID is reused.
	Identify func(pid int) (string, bool)
	Kill     func(pid int) error

	mu sync.Mutex
}

type keepaliveRecord struct {
	PID      int    `json:"pid"`
	Identity string `json:"identity"`
}

func (k *Keepalive) load() (keepaliveRecord, bool) {
	data, err := os.ReadFile(k.Path)
	if err != nil {
		return keepaliveRecord{}, false
	}
	var r keepaliveRecord
	if json.Unmarshal(data, &r) != nil || r.PID <= 0 {
		return keepaliveRecord{}, false
	}
	identity, ok := k.Identify(r.PID)
	return r, ok && identity == r.Identity
}

// Ensure starts the keepalive unless the recorded one still runs.
func (k *Keepalive) Ensure(t Target) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, alive := k.load(); alive {
		return nil
	}
	inv := t.Keepalive()
	p, err := k.Runner.Start(inv.Argv, inv.Env)
	if err != nil {
		return err
	}
	identity, _ := k.Identify(p.PID())
	data, _ := json.Marshal(keepaliveRecord{PID: p.PID(), Identity: identity})
	if err := os.MkdirAll(filepath.Dir(k.Path), 0700); err != nil {
		return err
	}
	return os.WriteFile(k.Path, data, 0600)
}

// Stop ends the recorded keepalive if it is still the same process.
func (k *Keepalive) Stop() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	r, alive := k.load()
	_ = os.Remove(k.Path)
	if !alive {
		return nil
	}
	return k.Kill(r.PID)
}
