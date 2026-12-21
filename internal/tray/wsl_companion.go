package tray

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/wsl"
)

// WSLCompanionState describes the optional WSL secondary host when the tray
// runs Windows native webmux.exe as its primary entry.
type WSLCompanionState string

const (
	CompanionDisabled     WSLCompanionState = "disabled"
	CompanionNoWSL        WSLCompanionState = "no-wsl"
	CompanionNotInstalled WSLCompanionState = "not-installed"
	CompanionStopped      WSLCompanionState = "stopped"
	CompanionStarting     WSLCompanionState = "starting"
	CompanionRunning      WSLCompanionState = "running"
	CompanionError        WSLCompanionState = "error"
)

// WSLCompanionSnapshot is an immutable UI view of the optional WSL host.
type WSLCompanionSnapshot struct {
	State          WSLCompanionState
	Distro         string
	LocalURL       string
	Synced         bool
	RestartPending bool
	Reason         string
}

// WSLCompanionOptions configure one WSLCompanion coordinator.
type WSLCompanionOptions struct {
	HostID          string // defaults to "wsl"
	WSL             *WSLService
	Primary         ManagedService
	Mode            WSLHostMode
	Distro          string
	AutoStart       bool
	PrimaryListen   func() string
	PrimaryRunning  func() bool
	ListenOverride  string
	PollInterval    time.Duration
	StartTimeout    time.Duration
	Redact          func(secret string) func()
	OnChange        func(WSLCompanionSnapshot)
	OnConfigChanged func()
	Logf            func(format string, args ...any)
}

// WSLCompanion discovers, optionally starts, and syncs a WSL WebMux instance
// into the Windows native server's [[hosts]] configuration. Operations are
// serialized by opMu so concurrent triggers never race on config.toml or leak
// WSLService handles.
type WSLCompanion struct {
	opMu sync.Mutex

	mu          sync.Mutex
	o           WSLCompanionOptions
	snap        WSLCompanionSnapshot
	startedHere bool
	closed      bool
}

func normalizeCompanionOptions(o WSLCompanionOptions) WSLCompanionOptions {
	if o.HostID == "" {
		o.HostID = "wsl"
	}
	if o.PollInterval <= 0 {
		o.PollInterval = 500 * time.Millisecond
	}
	if o.StartTimeout <= 0 {
		o.StartTimeout = 30 * time.Second
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	return o
}

// NewWSLCompanion constructs a WSLCompanion for a Windows-native primary tray.
func NewWSLCompanion(o WSLCompanionOptions) *WSLCompanion {
	o = normalizeCompanionOptions(o)
	initial := WSLCompanionSnapshot{State: CompanionStopped, Distro: o.Distro}
	if o.Mode == WSLHostOff {
		initial.State = CompanionDisabled
	}
	return &WSLCompanion{o: o, snap: initial}
}

// Configure updates the companion's target and policy in place, preserving
// startedHere when the WSL target did not change, retiring idle tray-managed
// instances when switching distros, and closing replaced handles.
func (c *WSLCompanion) Configure(o WSLCompanionOptions) {
	o = normalizeCompanionOptions(o)
	c.opMu.Lock()
	defer c.opMu.Unlock()

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		if o.WSL != nil {
			o.WSL.Close()
		}
		return
	}
	oldWSL := c.o.WSL
	wasStarted := c.startedHere
	sameWSL := oldWSL != nil && o.WSL != nil && oldWSL.TargetKey() == o.WSL.TargetKey()
	if sameWSL {
		// Keep the existing WSLService and its client + startedHere state.
		o.WSL = oldWSL
		oldWSL = nil
		wasStarted = false
	} else {
		c.startedHere = false
	}
	c.o = o
	c.snap.Distro = o.Distro
	c.mu.Unlock()

	if oldWSL != nil {
		if wasStarted {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = stopIdleCompanion(ctx, oldWSL)
			cancel()
		}
		oldWSL.Close()
	}
}

// Close marks the companion closed and releases its WSLService resources.
func (c *WSLCompanion) Close() {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	c.closed = true
	wsl := c.o.WSL
	c.o.WSL = nil
	c.mu.Unlock()
	if wsl != nil {
		wsl.Close()
	}
}

// ClearRestartPending clears RestartPending after the Windows native primary
// server restarts to pick up updated [[hosts]] entries.
func (c *WSLCompanion) ClearRestartPending() {
	c.mu.Lock()
	if c.closed || !c.snap.RestartPending {
		c.mu.Unlock()
		return
	}
	c.snap.RestartPending = false
	next := c.snap
	cb := c.o.OnChange
	c.mu.Unlock()
	if cb != nil {
		cb(next)
	}
}

// Snapshot returns the latest immutable companion state.
func (c *WSLCompanion) Snapshot() WSLCompanionSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

func (c *WSLCompanion) options() (WSLCompanionOptions, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.o, c.closed
}

func (c *WSLCompanion) setSnapshot(next WSLCompanionSnapshot) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	changed := c.snap != next
	c.snap = next
	cb := c.o.OnChange
	c.mu.Unlock()
	if changed && cb != nil {
		cb(next)
	}
}

// MarkNoWSL records that WSL is unavailable on this machine and removes any
// stale managed host entry from the native server's config.toml.
func (c *WSLCompanion) MarkNoWSL(ctx context.Context) WSLCompanionSnapshot {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	o, closed := c.options()
	if closed {
		return c.Snapshot()
	}
	snap := WSLCompanionSnapshot{State: CompanionNoWSL, Distro: o.Distro}
	if o.Primary != nil && o.Primary.IsNative() {
		if changed, err := o.Primary.RemoveHost(ctx, o.HostID); err == nil && changed {
			snap.RestartPending = true
			c.setSnapshot(snap)
			if o.OnConfigChanged != nil {
				o.OnConfigChanged()
			}
			return snap
		}
	}
	c.setSnapshot(snap)
	return snap
}

// Sync probes WSL, starts the WSL WebMux instance when configured and stopped,
// and syncs its loopback URL + token into the Windows native server's [[hosts]].
func (c *WSLCompanion) Sync(ctx context.Context, startIfStopped bool) WSLCompanionSnapshot {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.syncLocked(ctx, startIfStopped)
}

func (c *WSLCompanion) syncLocked(ctx context.Context, startIfStopped bool) WSLCompanionSnapshot {
	o, closed := c.options()
	if closed {
		return c.Snapshot()
	}
	if o.Mode == WSLHostOff || o.WSL == nil || o.Primary == nil {
		snap := WSLCompanionSnapshot{State: CompanionDisabled, Distro: o.Distro}
		if o.WSL != nil && o.Primary != nil && o.Primary.IsNative() {
			snap.Reason = c.retireLocked(ctx, o)
		}
		if o.Primary != nil && o.Primary.IsNative() {
			if changed, err := o.Primary.RemoveHost(ctx, o.HostID); err == nil && changed {
				snap.RestartPending = true
				c.setSnapshot(snap)
				if o.OnConfigChanged != nil {
					o.OnConfigChanged()
				}
				return snap
			}
		}
		c.setSnapshot(snap)
		return snap
	}

	if _, err := o.WSL.Check(ctx); err != nil {
		snap := WSLCompanionSnapshot{Distro: o.Distro, Reason: err.Error()}
		definitiveAbsence := false
		switch {
		case errors.Is(err, ErrNoWSL):
			snap.State = CompanionNoWSL
			definitiveAbsence = true
		case errors.Is(err, ErrWebmuxMissing), errors.Is(err, ErrWebmuxTooOld):
			snap.State = CompanionNotInstalled
			definitiveAbsence = true
		default:
			snap.State = CompanionError
		}
		if definitiveAbsence && o.Primary.IsNative() {
			if changed, rmErr := o.Primary.RemoveHost(ctx, o.HostID); rmErr == nil && changed {
				snap.RestartPending = true
				c.setSnapshot(snap)
				if o.OnConfigChanged != nil {
					o.OnConfigChanged()
				}
				return snap
			}
		}
		c.setSnapshot(snap)
		return snap
	}

	status, err := o.WSL.Status(ctx)
	if err != nil {
		snap := WSLCompanionSnapshot{State: CompanionError, Distro: o.Distro, Reason: err.Error()}
		c.setSnapshot(snap)
		return snap
	}

	primaryListen := ""
	if o.PrimaryListen != nil {
		primaryListen = o.PrimaryListen()
	}
	primaryPort := extractPort(primaryListen)
	if primaryPort == "" {
		primaryPort = "7681"
	}

	// On WSL2 mirrored networking, WSL `status --json` falls back to probing
	// localhost:7681 when WSL has no local socket/record and can hit our own
	// running Windows native server. Treat that as WSL stopped so we start WSL
	// on a non-colliding port instead of reporting a false collision.
	if status.State == contract.StateRunning && !status.Record && !status.LocalAPI &&
		portsCollide(status.URLs.Local, status.Listen, primaryPort) &&
		o.PrimaryRunning != nil && o.PrimaryRunning() {
		status.State = contract.StateStopped
	}

	migrated := false
	wantStart := startIfStopped || o.AutoStart || o.Mode == WSLHostOn
	if status.State == contract.StateRunning && portsCollide(status.URLs.Local, status.Listen, primaryPort) {
		listenOverride := chooseListenOverride(o.ListenOverride, primaryListen, status.Listen)
		canMigrate := wantStart &&
			status.Launcher == contract.LauncherWindowsTray &&
			status.Sessions != nil && *status.Sessions == 0 &&
			!portsCollide("", listenOverride, primaryPort)
		if !canMigrate {
			return c.reportPortCollision(ctx, o, status, primaryPort)
		}
		o.Logf("wsl companion: migrating idle tray-managed WSL instance off primary port %s", primaryPort)
		if err := o.WSL.Shutdown(ctx, false, false); err != nil {
			o.Logf("wsl companion: shutdown colliding WSL failed: %v", err)
			return c.reportPortCollision(ctx, o, status, primaryPort)
		}
		if err := waitForWSLStopped(ctx, o); err != nil {
			o.Logf("wsl companion: wait for colliding WSL stop failed: %v", err)
			return c.reportPortCollision(ctx, o, status, primaryPort)
		}
		status.State = contract.StateStopped
		migrated = true
	}

	if status.State != contract.StateRunning {
		if !wantStart {
			snap := WSLCompanionSnapshot{State: CompanionStopped, Distro: o.Distro}
			c.setSnapshot(snap)
			return snap
		}
		listenOverride := chooseListenOverride(o.ListenOverride, primaryListen, status.Listen)
		c.setSnapshot(WSLCompanionSnapshot{State: CompanionStarting, Distro: o.Distro})
		proc, err := o.WSL.StartTrayWithListen(listenOverride)
		if err != nil {
			snap := WSLCompanionSnapshot{State: CompanionError, Distro: o.Distro, Reason: err.Error()}
			c.setSnapshot(snap)
			return snap
		}
		c.mu.Lock()
		c.startedHere = true
		c.mu.Unlock()
		status, err = waitForWSLRunning(ctx, o, proc)
		if err != nil {
			c.mu.Lock()
			c.startedHere = false
			c.mu.Unlock()
			snap := WSLCompanionSnapshot{State: CompanionError, Distro: o.Distro, Reason: err.Error()}
			c.setSnapshot(snap)
			return snap
		}
	}

	localURL := strings.TrimSpace(status.URLs.Local)
	if localURL == "" {
		snap := WSLCompanionSnapshot{State: CompanionError, Distro: o.Distro, Reason: "WSL WebMux 未报告本地地址"}
		c.setSnapshot(snap)
		return snap
	}
	if portsCollide(localURL, status.Listen, primaryPort) {
		return c.reportPortCollision(ctx, o, status, primaryPort)
	}
	token := ""
	if status.TokenConfigured {
		tok, tokErr := o.WSL.Token(ctx)
		if tokErr != nil {
			// Preserve an existing configured downstream token on transient errors.
			o.Logf("wsl companion token: %v", tokErr)
			snap := WSLCompanionSnapshot{
				State:    CompanionError,
				Distro:   o.Distro,
				LocalURL: localURL,
				Reason:   "读取 WSL Token 失败：" + tokErr.Error(),
			}
			c.setSnapshot(snap)
			return snap
		}
		token = tok
	}
	var release func()
	if token != "" && o.Redact != nil {
		release = o.Redact(token)
	}
	changed, err := o.Primary.SetHost(ctx, HostEntry{
		ID:       o.HostID,
		Name:     WSLHostDisplayName(o.Distro),
		URL:      localURL,
		Platform: "wsl",
		Distro:   wsl.InferDistroFromName(o.Distro),
		Token:    token,
	})
	if release != nil {
		release()
	}
	if err != nil {
		snap := WSLCompanionSnapshot{
			State:    CompanionError,
			Distro:   o.Distro,
			LocalURL: localURL,
			Reason:   err.Error(),
		}
		c.setSnapshot(snap)
		return snap
	}
	snap := WSLCompanionSnapshot{
		State:          CompanionRunning,
		Distro:         o.Distro,
		LocalURL:       localURL,
		Synced:         true,
		RestartPending: changed,
	}
	c.setSnapshot(snap)
	if (changed || migrated) && o.OnConfigChanged != nil {
		o.OnConfigChanged()
	}
	return snap
}

// retireLocked stops an idle tray-launched WSL instance while the Windows
// native backend runs: the tray runs one backend at a time. An instance with
// sessions, or one whose session count is unknown, keeps running unaggregated
// and the returned reason tells the user how to reach it.
func (c *WSLCompanion) retireLocked(ctx context.Context, o WSLCompanionOptions) string {
	status, err := o.WSL.Status(ctx)
	// Without a WSL record or socket, status may come from the native server
	// itself through mirrored localhost.
	if err != nil || status.State != contract.StateRunning || status.Launcher != contract.LauncherWindowsTray ||
		(!status.Record && !status.LocalAPI) {
		return ""
	}
	if status.Sessions != nil && *status.Sessions == 0 {
		err := o.WSL.Shutdown(ctx, false, false)
		if err == nil {
			c.mu.Lock()
			c.startedHere = false
			c.mu.Unlock()
			o.Logf("wsl companion: stopped idle tray-launched WSL instance (single backend)")
			return ""
		}
		o.Logf("wsl companion: stop idle WSL instance failed: %v", err)
	}
	return retainedWSLReason(status.Sessions)
}

func (c *WSLCompanion) reportPortCollision(ctx context.Context, o WSLCompanionOptions, status contract.StatusV1, primaryPort string) WSLCompanionSnapshot {
	snap := WSLCompanionSnapshot{
		State:    CompanionError,
		Distro:   o.Distro,
		LocalURL: strings.TrimSpace(status.URLs.Local),
		Reason:   portCollisionReason(primaryPort, status.Sessions),
	}
	if o.Primary != nil && o.Primary.IsNative() {
		if changed, err := o.Primary.RemoveHost(ctx, o.HostID); err == nil && changed {
			snap.RestartPending = true
			c.setSnapshot(snap)
			if o.OnConfigChanged != nil {
				o.OnConfigChanged()
			}
			return snap
		}
	}
	c.setSnapshot(snap)
	return snap
}

// ErrCompanionSync distinguishes post-install failures from installer errors.
var ErrCompanionSync = errors.New("WSL 中的 webmux 已安装，协同主机同步失败")

// Install installs the release Linux server into WSL and syncs it.
func (c *WSLCompanion) Install(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	o, closed := c.options()
	if closed {
		return context.Canceled
	}
	if o.WSL == nil {
		return ErrNoWSL
	}
	if err := o.WSL.Install(ctx); err != nil {
		return err
	}
	snap := c.syncLocked(ctx, true)
	if !snap.Synced {
		if snap.Reason == "" {
			return ErrCompanionSync
		}
		return fmt.Errorf("%w：%s", ErrCompanionSync, snap.Reason)
	}
	return nil
}
