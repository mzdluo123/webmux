//go:build windows

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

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
	name := flags.String("name", "", "Windows service name when running under SCM")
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
	return multigate.DecodeClusterConfig(bytes.NewReader(raw))
}

func resolveWinControllerServiceName(cliName, cfgName string) string {
	if s := strings.TrimSpace(cliName); s != "" {
		return s
	}
	if s := strings.TrimSpace(cfgName); s != "" {
		return s
	}
	return defaultWinControllerServiceName
}

func runWinClusterControllerEntry(serviceName, configPath string) error {
	cfg, err := loadWinClusterControllerConfig(configPath)
	if err != nil {
		return err
	}
	svcName := resolveWinControllerServiceName(serviceName, cfg.ServiceName)
	if isSvc, err := winnode.IsWindowsService(); err == nil && isSvc {
		return winnode.RunService(svcName, func(ctx context.Context) error {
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
	return multigate.ServeCluster(ctx, cfg)
}
