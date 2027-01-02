//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
)

type (
	winControllerEndpointConfig = controllerEndpointConfig
	winClusterNodeConfig        = clusterNodeConfig
	winSingleWorkerProvider     = singleWorkerProvider
)

func parseWinClusterNode(b []byte) (clusterNodeConfig, error) {
	return parseClusterNode(b)
}

func validatePlatformNodeConfig(cfg clusterNodeConfig) error {
	if cfg.LauncherSocket != "" || cfg.AdminSocket != "" || cfg.MinimumUID != 0 || cfg.OIDC != nil {
		return errors.New("linux multi-user fields are not supported on Windows")
	}
	switch cfg.Mode {
	case "single-user":
		if cfg.WorkerDir != "" {
			return errors.New("multi-user fields are not allowed in single-user mode")
		}
		if cfg.Shell != "" && !cleanAbsPath(cfg.Shell) {
			return errors.New("shell must be an absolute clean path")
		}
		if cfg.StateDir != "" && !cleanAbsPath(cfg.StateDir) {
			return errors.New("state_dir must be an absolute clean path")
		}
		return nil
	case "multi-user":
		if cfg.Shell != "" || cfg.StateDir != "" {
			return errors.New("single-user fields are not allowed in multi-user mode")
		}
		if cfg.WorkerDir != "" && !cleanAbsPath(cfg.WorkerDir) {
			return errors.New("worker_dir must be an absolute clean path")
		}
		return nil
	default:
		return errors.New("unsupported node mode")
	}
}

func resolveWinNodeServiceName(cliName, cfgName string) string {
	if s := strings.TrimSpace(cliName); s != "" {
		return s
	}
	if s := strings.TrimSpace(cfgName); s != "" {
		return s
	}
	return winnode.DefaultServiceName
}

func runWinClusterNodeEntry(serviceName, configPath string) error {
	b, err := readNodeFile(configPath, maxClusterNodeConfigBytes, false)
	if err != nil {
		return fmt.Errorf("read node config: %w", err)
	}
	cfg, err := parseClusterNode(b)
	if err != nil {
		return err
	}
	targets, err := loadControllerTargets(filepath.Dir(configPath), cfg)
	if err != nil {
		return err
	}
	origin, err := parseClusterOriginURL(cfg.effectiveWorkerOrigin())
	if err != nil {
		return err
	}

	runTunnel, onShutdown, err := buildWinNodeRuntime(configPath, cfg, targets, origin)
	if err != nil {
		return err
	}
	if isSvc, err := winnode.IsWindowsService(); err == nil && isSvc {
		return winnode.RunService(resolveWinNodeServiceName(serviceName, cfg.ServiceName), runTunnel, onShutdown)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	defer onShutdown()
	if err = runTunnel(ctx); ctx.Err() != nil {
		return nil
	}
	return err
}

func buildWinNodeRuntime(configPath string, cfg clusterNodeConfig, targets []multiregistry.DataEndpointTarget, origin *url.URL) (func(context.Context) error, func(), error) {
	if cfg.Mode == "single-user" {
		stateDir := cfg.StateDir
		if stateDir == "" {
			stateDir = filepath.Join(filepath.Dir(configPath), "state")
		}
		if err := os.MkdirAll(stateDir, 0700); err != nil {
			return nil, nil, err
		}
		if err := winnode.ProtectAdminDir(stateDir); err != nil {
			return nil, nil, fmt.Errorf("protect single-user state directory ACL: %w", err)
		}
		if cfg.Shell != "" {
			if err := os.Setenv("SHELL", cfg.Shell); err != nil {
				return nil, nil, err
			}
		}
		workerCtx, workerCancel := context.WithCancel(context.Background())
		provider := &singleWorkerProvider{cfg: cfg, conns: make(chan net.Conn), done: make(chan struct{})}
		workerDone := make(chan error, 1)
		go func() { workerDone <- serveWorkerCommon(workerCtx, provider, origin, stateDir, nil) }()
		slog.Info("fleet windows single-user node", "node", cfg.ID, "controllers", len(targets))
		runTunnel := func(tunnelCtx context.Context) error {
			return multiregistry.RunDataEndpoints(tunnelCtx, targets, cfg.ControllerStrategy, provider.prepare)
		}
		onShutdown := func() {
			workerCancel()
			_ = provider.Close()
			select {
			case <-workerDone:
			case <-time.After(10 * time.Second):
			}
		}
		return runTunnel, onShutdown, nil
	}

	workerDir := cfg.WorkerDir
	if workerDir == "" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			workerDir = filepath.Join(pd, "webmux", "workers")
		} else {
			workerDir = filepath.Join(filepath.Dir(configPath), "workers")
		}
	}
	exePath, err := os.Executable()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve executable path: %w", err)
	}
	launcher, err := winnode.NewOSWinLauncher(workerDir, exePath, origin.String())
	if err != nil {
		return nil, nil, err
	}
	mgr, err := winnode.NewSessionManager(launcher, origin)
	if err != nil {
		_ = launcher.Shutdown(context.Background())
		return nil, nil, err
	}
	provider := &winMultiWorkerProvider{cfg: cfg, manager: mgr}
	slog.Info("fleet windows multi-user node", "node", cfg.ID, "controllers", len(targets))
	runTunnel := func(tunnelCtx context.Context) error {
		return multiregistry.RunDataEndpoints(tunnelCtx, targets, cfg.ControllerStrategy, provider.prepare)
	}
	onShutdown := func() {
		mgr.Close()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = launcher.Shutdown(shutCtx)
	}
	return runTunnel, onShutdown, nil
}

type winMultiWorkerProvider struct {
	cfg     clusterNodeConfig
	manager *winnode.SessionManager
}

func (p *winMultiWorkerProvider) prepare(ctx context.Context, spec multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
	if p == nil || p.manager == nil || ctx.Err() != nil || !validateMultiUserStreamSpec(spec, p.cfg.ID, p.cfg.Grant) {
		return nil, multiregistry.ErrAttachment
	}
	id := winnode.TunnelIdentity{
		Handle: spec.Identity.Handle, Subject: spec.Identity.Subject, Username: spec.Identity.Username,
	}
	slog.Info("fleet windows multi-user stream", "node", p.cfg.ID, "subject", id.Subject, "username", id.Username, "source_ip", spec.SourceIP.String())
	return func(ctx context.Context, ws *websocket.Conn) error {
		return bridgeClusterTunnelConn(ctx, ws, func(life context.Context, workerEnd net.Conn) error {
			return p.manager.ServeTunnel(life, workerEnd, id, spec.SourceIP)
		})
	}, nil
}
