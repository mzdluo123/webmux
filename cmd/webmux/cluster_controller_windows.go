//go:build windows

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/api"
)

const (
	defaultWinControllerServiceName = "WebMuxController"
	maxWinClusterConfigBytes        = 1 << 20
)

func winClusterControllerDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "fleet-controller" {
		args = args[1:]
	}
	if len(args) >= 1 && args[0] == "service" {
		return winClusterControllerServiceDispatch(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("webmux fleet-controller", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { printWinFleetControllerUsage(stderr) }
	path := flags.String("config", "", "absolute path to cluster controller JSON configuration")
	name := flags.String("name", defaultWinControllerServiceName, "Windows service name when running under SCM")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 || *path == "" {
		printWinFleetControllerUsage(stderr)
		return 2
	}
	absPath, err := filepath.Abs(*path)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller:", err)
		return 1
	}
	if err := runWinClusterControllerEntry(*name, absPath); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller:", err)
		return 1
	}
	return 0
}

func printWinFleetControllerUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  webmux fleet-controller --config <path> [--name WebMuxController]")
	_, _ = fmt.Fprintln(w, "  webmux fleet-controller service <install|uninstall|start|stop|pause|continue|status> [flags]")
}

func printWinFleetControllerServiceUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  webmux fleet-controller service install --config <path> [--name WebMuxController] [--start]")
	_, _ = fmt.Fprintln(w, "  webmux fleet-controller service uninstall [--name WebMuxController]")
	_, _ = fmt.Fprintln(w, "  webmux fleet-controller service <start|stop|pause|continue|status> [--name WebMuxController]")
}

func winClusterControllerServiceDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printWinFleetControllerServiceUsage(stdout)
		return 0
	}
	action := strings.ToLower(args[0])
	flags := flag.NewFlagSet("webmux fleet-controller service "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { printWinFleetControllerServiceUsage(stderr) }
	name := flags.String("name", defaultWinControllerServiceName, "Windows service name")
	configPath := flags.String("config", "", "path to cluster controller JSON configuration")
	var startNow *bool
	if action == "install" {
		startNow = flags.Bool("start", false, "start the service immediately after installation")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 {
		printWinFleetControllerServiceUsage(stderr)
		return 2
	}

	switch action {
	case "install":
		return winClusterControllerServiceInstall(*name, *configPath, *startNow, stdout, stderr)
	case "uninstall":
		if err := winnode.UninstallService(*name); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service uninstall:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Uninstalled Windows service %q\n", *name)
		return 0
	case "start", "stop", "pause", "continue":
		if err := winnode.ControlService(*name, action); err != nil {
			_, _ = fmt.Fprintf(stderr, "webmux fleet-controller service %s: %v\n", action, err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Service %q: %s complete\n", *name, action)
		return 0
	case "status":
		state, err := winnode.ServiceStatus(*name)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service status:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", *name, state)
		return 0
	default:
		printWinFleetControllerServiceUsage(stderr)
		return 2
	}
}

func winClusterControllerServiceInstall(name, configPath string, startNow bool, stdout, stderr io.Writer) int {
	if configPath == "" {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service install: --config is required")
		return 2
	}
	absCfg, err := filepath.Abs(configPath)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service install:", err)
		return 1
	}
	if _, err := loadWinClusterControllerConfig(absCfg); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service install: invalid config:", err)
		return 1
	}
	exePath, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service install: locate executable:", err)
		return 1
	}
	display := "WebMux Cluster Controller"
	if name != defaultWinControllerServiceName {
		display = fmt.Sprintf("WebMux Cluster Controller (%s)", name)
	}
	const desc = "WebMux OIDC cluster controller and outbound WSS tunnel coordinator"
	svcArgs := []string{"fleet-controller", "--config", absCfg}
	if name != defaultWinControllerServiceName {
		svcArgs = append(svcArgs, "--name", name)
	}
	if err := winnode.InstallService(name, display, desc, exePath, svcArgs); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service install:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Installed Windows service %q (LocalSystem, automatic start)\n", name)
	if startNow {
		if err := winnode.ControlService(name, "start"); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-controller service start:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Started Windows service %q\n", name)
	}
	return 0
}

func loadWinClusterControllerConfig(path string) (multigate.ClusterConfig, error) {
	raw, err := readWinNodeFile(path, maxWinClusterConfigBytes)
	if err != nil {
		return multigate.ClusterConfig{}, err
	}
	var cfg multigate.ClusterConfig
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return multigate.ClusterConfig{}, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return multigate.ClusterConfig{}, errors.New("unexpected trailing data in cluster config")
	}
	if err := validateWinClusterAddresses(&cfg); err != nil {
		return multigate.ClusterConfig{}, err
	}
	return cfg, nil
}

func validateWinClusterAddresses(cfg *multigate.ClusterConfig) error {
	if cfg.TunnelListen == "" && !cfg.ListenTLS {
		return errors.New("cluster config requires TunnelListen or ListenTLS: true for outbound node WSS tunnels")
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:18277"
	}
	addr, err := netip.ParseAddrPort(cfg.Listen)
	if err != nil || addr.Port() == 0 {
		return errors.New("invalid Listen address")
	}
	if !cfg.ListenTLS && !addr.Addr().IsLoopback() {
		return errors.New("expected loopback listener when ListenTLS is false")
	}
	if cfg.TunnelListen != "" {
		taddr, parseErr := netip.ParseAddrPort(cfg.TunnelListen)
		if parseErr != nil || taddr.Port() == 0 {
			return errors.New("invalid TunnelListen address")
		}
	}
	return nil
}

func runWinClusterControllerEntry(serviceName, configPath string) error {
	if _, err := loadWinClusterControllerConfig(configPath); err != nil {
		return err
	}
	if isSvc, err := winnode.IsWindowsService(); err == nil && isSvc {
		return winnode.RunService(serviceName, func(ctx context.Context) error {
			return serveWinClusterController(ctx, configPath)
		}, nil)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serveWinClusterController(ctx, configPath); ctx.Err() != nil {
		return nil
	} else {
		return err
	}
}

func serveWinClusterController(ctx context.Context, configPath string) error {
	cfg, err := loadWinClusterControllerConfig(configPath)
	if err != nil {
		return err
	}
	cfg.Frontend = http.HandlerFunc(api.ServeFrontend)
	cfg.FrontendVersion = api.SetFrontendVersion

	cluster, err := multigate.NewClusterServer(ctx, cfg)
	if err != nil {
		return err
	}

	var (
		servers []*http.Server
		wg      sync.WaitGroup
	)
	errCh := make(chan error, 2)
	startServer := func(srv *http.Server, ln net.Listener) {
		servers = append(servers, srv)
		wg.Add(1)
		go func() {
			defer wg.Done()
			serveErr := srv.Serve(ln)
			if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				errCh <- serveErr
				return
			}
			errCh <- nil
		}()
	}

	if cfg.TunnelListen != "" {
		tl, listenErr := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.TunnelListen)
		if listenErr != nil {
			return listenErr
		}
		tunnelSrv := &http.Server{
			Addr:              cfg.TunnelListen,
			Handler:           cluster.Tunnel,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       90 * time.Second,
			MaxHeaderBytes:    65536,
			BaseContext:       func(net.Listener) context.Context { return ctx },
		}
		startServer(tunnelSrv, tls.NewListener(tl, cluster.TunnelTLS))
	}

	bl, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		for _, srv := range servers {
			_ = srv.Close()
		}
		wg.Wait()
		return err
	}
	browserHandler := cluster.Browser
	if cfg.ListenTLS {
		browserHandler = cluster.Combined
	}
	mainSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           browserHandler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    65536,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	if cfg.ListenTLS {
		bl = tls.NewListener(bl, cluster.TunnelTLS)
	}
	startServer(mainSrv, bl)
	slog.Info("fleet windows cluster controller listening", "listen", cfg.Listen, "tunnel_listen", cfg.TunnelListen, "listen_tls", cfg.ListenTLS)

	var runErr error
	select {
	case <-ctx.Done():
	case serveErr := <-errCh:
		runErr = serveErr
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		if shutErr := srv.Shutdown(shutdownCtx); shutErr != nil {
			_ = srv.Close()
		}
	}
	wg.Wait()
	return runErr
}
