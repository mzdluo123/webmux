package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/rainchan/webmux/internal/agentguide"
	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/internal/client"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/featureapi"
	"github.com/rainchan/webmux/internal/runtime"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/wire"
)

const runtimeLockRetryWindow = 1500 * time.Millisecond

// localRuntime is the runtime record and local API of the instance that
// holds the state directory's runtime lock. Any failure degrades to TCP only.
type localRuntime struct {
	dir        string
	lock       *runtime.Lock
	primary    bool
	socketPath string
	reattached int
	listener   net.Listener
	server     *http.Server
	written    bool
}

func (rt *localRuntime) isPrimary() bool {
	return rt != nil && rt.primary
}

func hasNonZeroPort(listen string) bool {
	_, port, err := net.SplitHostPort(listen)
	return err == nil && port != "" && port != "0"
}

// acquireRuntime executes Phase A of local runtime startup before features
// open: it acquires run/server.json.lock, publishes WEBMUX_SOCKET to the
// session manager, and reattaches surviving ptyd Sidecar sessions.
func acquireRuntime(ctx context.Context, c serverRun, m *session.Manager, guide *agentguide.Instance) *localRuntime {
	rt := &localRuntime{dir: runtime.Dir(c.StateDir)}
	if err := runtime.EnsureDir(rt.dir); err != nil {
		slog.Warn("runtime directory unavailable; runtime record, local API and PTY sidecar disabled", "error", err)
		m.DisableSidecar()
		return rt
	}
	lock, err := acquireLockWithRetry(ctx, rt.dir, hasNonZeroPort(c.Listen))
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		m.DisableSidecar()
		return rt
	}
	if errors.Is(err, runtime.ErrLocked) {
		slog.Warn("状态目录已被另一实例使用，运行时记录未写入；local API and PTY sidecar disabled", "state_dir", c.StateDir)
		m.DisableSidecar()
		return rt
	}
	if err != nil {
		slog.Warn("runtime lock unavailable; runtime record, local API and PTY sidecar disabled", "error", err)
		m.DisableSidecar()
		return rt
	}
	rt.lock = lock
	rt.primary = true
	if path, err := runtime.SocketPath(c.StateDir, os.Getenv); err != nil {
		slog.Warn("本机 API 不可用 (local API unavailable)", "error", err)
	} else {
		rt.socketPath = path
		// Sessions created or reattached from now on find the socket in WEBMUX_SOCKET.
		m.SetSocket(path)
		if guide != nil {
			guide.SetSocket(path)
		}
	}
	rt.reattached = m.ReattachAll(ctx)
	return rt
}

func acquireLockWithRetry(ctx context.Context, dir string, retry bool) (*runtime.Lock, error) {
	lock, err := runtime.AcquireLock(dir)
	if !errors.Is(err, runtime.ErrLocked) || !retry {
		return lock, err
	}
	deadline := time.Now().Add(runtimeLockRetryWindow)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		lock, err = runtime.AcquireLock(dir)
		if !errors.Is(err, runtime.ErrLocked) {
			return lock, err
		}
	}
	return nil, runtime.ErrLocked
}

// publish executes Phase B of local runtime startup after api.NewBridge: it
// opens the local Unix socket listener, builds the local API HTTP server, and
// writes run/server.json.
func (rt *localRuntime) publish(ctx context.Context, c serverRun, addr net.Addr, deps api.Deps, shutdown func(bool), features *featureServices, providers []accessProvider) {
	if !rt.primary || rt.lock == nil {
		return
	}
	m := deps.Manager
	identity, err := runtime.ProcessIdentity(os.Getpid())
	if err != nil {
		slog.Warn("process identity unavailable; runtime record and local API disabled", "error", err)
		return
	}
	record := runtime.Record{
		PID:              os.Getpid(),
		Identity:         identity,
		Version:          version,
		Listen:           addr.String(),
		ConfiguredListen: c.Listen,
		TokenConfigured:  c.Token != "",
		TokenFingerprint: runtime.TokenFingerprint(c.Token),
		TokenGenerated:   c.TokenGenerated,
		Launcher:         deps.Launcher,
		LogFile:          c.LogFile,
		StartedAt:        time.Now(),
	}
	if c.ConfigFound {
		record.ConfigPath = c.ConfigPath
	}
	if rt.socketPath != "" {
		if rt.listener, err = runtime.ListenSocket(rt.socketPath); err != nil {
			slog.Warn("本机 API 不可用 (local API unavailable)", "error", err)
			m.SetSocket("")
			if deps.Guide != nil {
				deps.Guide.SetSocket("")
			}
		} else {
			record.Socket = rt.socketPath
			localOptions := api.Local{
				Configuration:     func() contract.Configuration { return effectiveView(c, record, deps, features) },
				Status:            func() contract.StatusV1 { return localStatus(record, c, deps, features, providers) },
				Shutdown:          shutdown,
				PreservedSessions: m.PreservedSidecarCount,
				InSession:         m.ContainsProcess,
			}
			if features.tunnel != nil {
				localOptions.Tunnel = features.tunnel.SetEnabled
				localOptions.TunnelFailure = featureapi.LocalTunnelFailure
			}
			rt.server = &http.Server{
				Handler:           api.NewLocal(deps, localOptions),
				ReadHeaderTimeout: 10 * time.Second,
				IdleTimeout:       60 * time.Second,
				BaseContext:       func(net.Listener) context.Context { return ctx },
				ConnContext:       api.LocalConnContext,
			}
		}
	}
	if err := rt.lock.Write(record); err != nil {
		slog.Warn("runtime record not written", "error", err)
	} else {
		rt.written = true
	}
}

func localStatus(record runtime.Record, c serverRun, deps api.Deps, features *featureServices, providers []accessProvider) contract.StatusV1 {
	m := deps.Manager
	s := client.FromRecord(record, client.NetInterfaces)
	s.State = contract.StateRunning
	s.LocalAPI = true
	s.Bin = serverExecutable()
	sessions := len(m.List())
	s.Sessions = &sessions
	s.Health = contract.Health{Status: contract.HealthOK}
	client.ApplyConfig(&s, record, c.ConfigPath, c.ConfigExplicit)
	s.URLs.Access = accessLinks(providers)
	if features.tunnel != nil {
		tunnel := features.tunnel.Status()
		s.Tunnel = &tunnel
	}
	if deps.Relay != nil {
		state := deps.Relay.Control.Status()
		s.Relay = &state
		if link, ok := relayAccessLink(state); ok {
			s.URLs.Access = append(s.URLs.Access, link)
		}
	}
	if features.tailscale != nil {
		ts := features.tailscale.Summary()
		s.Tailscale = &ts
	}
	if c.Features.Has("notifications") {
		s.Push = &contract.PushStatus{}
		if features.push != nil {
			state := features.push.Status()
			s.Push = &contract.PushStatus{Enabled: state.Enabled, Available: state.Available, Error: state.Error, Subscriptions: state.Subscriptions}
		}
		if features.tunnel != nil {
			if host := features.tunnel.Settings().Hostname; host != "" {
				s.Push.PublicOrigin = "https://" + host
			}
		}
	}
	if deps.Auth != nil {
		summary := wire.AuthSummary(deps.Auth.Summary())
		s.Auth = &summary
		s.TokenConfigured = s.TokenConfigured || summary.State == contract.AuthAccessKey
	}
	if deps.InstalledVersion != nil {
		s.InstalledVersion = deps.InstalledVersion()
	}
	return s
}

// serve starts the local API; the listener was bound by publish.
func (rt *localRuntime) serve() {
	if rt.server == nil {
		return
	}
	go func() {
		if err := rt.server.Serve(runtime.PeerListener(rt.listener)); err != nil && err != http.ErrServerClosed {
			slog.Warn("local API stopped", "error", err)
		}
	}()
}

// stopServer stops the local API (which unlinks the socket) and deletes the
// runtime record, leaving server.json.lock held until releaseLock runs last.
func (rt *localRuntime) stopServer(ctx context.Context) {
	if rt.server != nil {
		if err := rt.server.Shutdown(ctx); err != nil {
			_ = rt.server.Close()
		}
	}
	if rt.listener != nil {
		_ = rt.listener.Close()
	}
	if rt.written {
		if err := rt.lock.Remove(os.Getpid()); err != nil {
			slog.Warn("runtime record removal failed", "error", err)
		}
	}
}

func (rt *localRuntime) releaseLock() {
	if rt.lock != nil {
		rt.lock.Release()
	}
}
