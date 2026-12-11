package tray

import (
	"context"
	"sync"

	"github.com/rainchan/webmux/internal/contract"
)

// TargetService is the supervisor's Service. A concrete service is bound to
// one backend/distribution and set of paths, while settings change at runtime:
// the supervisor stops a running instance through the old target and then
// starts through the new one, and path changes apply at the next start.
type TargetService struct {
	build func(Settings) ManagedService

	mu      sync.Mutex
	cur     ManagedService
	pending *Settings
}

// NewTargetService wraps a WSLService builder for backward compatibility.
func NewTargetService(build func(Settings) *WSLService, s Settings) *TargetService {
	return NewManagedTargetService(func(cfg Settings) ManagedService { return build(cfg) }, s)
}

// NewManagedTargetService creates a TargetService that can switch between
// Windows native and WSL backends at runtime.
func NewManagedTargetService(build func(Settings) ManagedService, s Settings) *TargetService {
	return &TargetService{build: build, cur: build(s)}
}

// Current is the active backend service for calls outside the supervisor.
func (t *TargetService) Current() ManagedService {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cur
}

// CurrentWSL returns the active WSLService when the primary backend is WSL, or nil.
func (t *TargetService) CurrentWSL() *WSLService {
	ws, _ := t.Current().(*WSLService)
	return ws
}

// IsNative reports whether the active primary backend is Windows native.
func (t *TargetService) IsNative() bool {
	return t.Current().IsNative()
}

// TargetChange classifies how a Settings update affects the primary service so
// the supervisor and tray UI agree on confirmation, restarts, and rechecks.
type TargetChange struct {
	BackendChanged bool // resolved backend switched (windows <-> wsl)
	NativePaths    bool // active backend is windows and native exe/config/log changed
	DistroChanged  bool // active backend is wsl and distro changed
	ModeChanged    bool // active backend is wsl and launch mode changed
	BinaryChanged  bool // primary executable or target changed, requiring recheck
}

// NeedsStop reports whether applying the change must stop a running primary server.
func (c TargetChange) NeedsStop() bool {
	return c.BackendChanged || c.NativePaths || c.DistroChanged || c.ModeChanged
}

// NeedsRefresh reports whether a non-running primary server must reset and refresh.
func (c TargetChange) NeedsRefresh() bool {
	return c.BackendChanged || c.NativePaths || c.DistroChanged
}

// ClassifyChange compares old and next using TargetService's builder so both
// supervisor and UI make identical backend/target transition decisions.
func (t *TargetService) ClassifyChange(old, next Settings) TargetChange {
	a := t.build(old)
	b := t.build(next)
	oldNative := a.IsNative()
	nextNative := b.IsNative()
	keyChanged := a.TargetKey() != b.TargetKey()
	a.Close()
	b.Close()

	c := TargetChange{
		BackendChanged: oldNative != nextNative,
	}
	if !c.BackendChanged && nextNative {
		c.NativePaths = keyChanged
	}
	if !c.BackendChanged && !nextNative {
		c.DistroChanged = old.Distro != next.Distro
		c.ModeChanged = old.Mode != next.Mode
	}
	c.BinaryChanged = c.BackendChanged || c.NativePaths || c.DistroChanged || (!nextNative && old.Webmux != next.Webmux)
	return c
}

func (t *TargetService) Retarget(s Settings, now bool) {
	t.mu.Lock()
	if !now {
		t.pending = &s
		t.mu.Unlock()
		return
	}
	t.pending = nil
	old := t.swap(s)
	t.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// Settle applies a pending retarget once nothing runs; it reports whether
// the target changed so the caller can refresh the status.
func (t *TargetService) Settle() bool {
	t.mu.Lock()
	if t.pending == nil {
		t.mu.Unlock()
		return false
	}
	old := t.swap(*t.pending)
	t.pending = nil
	t.mu.Unlock()
	if old != nil {
		old.Close()
		return true
	}
	return false
}

func (t *TargetService) swap(s Settings) ManagedService {
	next := t.build(s)
	if t.cur.TargetKey() == next.TargetKey() {
		next.Close()
		return nil
	}
	old := t.cur
	t.cur = next
	return old
}

func (t *TargetService) Check(ctx context.Context) (BuildInfo, error) {
	t.mu.Lock()
	var old ManagedService
	if t.pending != nil {
		old = t.swap(*t.pending)
		t.pending = nil
	}
	cur := t.cur
	t.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return cur.Check(ctx)
}

func (t *TargetService) Detect(ctx context.Context) Detection {
	return t.Current().Detect(ctx)
}

func (t *TargetService) Status(ctx context.Context) (contract.StatusV1, error) {
	return t.Current().Status(ctx)
}

func (t *TargetService) Watch(ctx context.Context, sessions func(SessionCounts)) error {
	return t.Current().Watch(ctx, sessions)
}

func (t *TargetService) StartTray(ctx context.Context) (Process, error) {
	return t.Current().StartTray(ctx)
}

func (t *TargetService) Shutdown(ctx context.Context, force, killSessions bool) error {
	return t.Current().Shutdown(ctx, force, killSessions)
}

func (t *TargetService) ForceStop(ctx context.Context, killSessions bool) (contract.StopV1, error) {
	return t.Current().ForceStop(ctx, killSessions)
}

func (t *TargetService) Systemctl(ctx context.Context, action string) error {
	return t.Current().Systemctl(ctx, action)
}

func (t *TargetService) UnitFailed(ctx context.Context) bool {
	return t.Current().UnitFailed(ctx)
}

func (t *TargetService) Keepalive(on bool) error {
	return t.Current().Keepalive(on)
}

func (t *TargetService) Token(ctx context.Context) (string, error) {
	return t.Current().Token(ctx)
}

func (t *TargetService) ConfigInit(ctx context.Context) error {
	return t.Current().ConfigInit(ctx)
}

func (t *TargetService) ConfigListen(ctx context.Context, listen string) error {
	return t.Current().ConfigListen(ctx, listen)
}

func (t *TargetService) Install(ctx context.Context) error {
	return t.Current().Install(ctx)
}

func (t *TargetService) SetTunnel(ctx context.Context, enabled bool) (contract.TunnelStatus, error) {
	return t.Current().SetTunnel(ctx, enabled)
}

func (t *TargetService) Close() {
	t.Current().Close()
}
