//go:build windows

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/pathutil"
)

const defaultWinStandaloneServiceName = "WebMux"

func winStandaloneServiceDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "service" {
		args = args[1:]
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printWinStandaloneServiceUsage(stdout)
		return 0
	}
	action := strings.ToLower(args[0])
	flags := flag.NewFlagSet("webmux service "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { printWinStandaloneServiceUsage(stderr) }
	name := flags.String("name", defaultWinStandaloneServiceName, "Windows service name")
	configPath := flags.String("config", "", "path to WebMux TOML configuration")
	var startNow *bool
	if action == "install" {
		startNow = flags.Bool("start", false, "start the service immediately after installation")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 {
		printWinStandaloneServiceUsage(stderr)
		return 2
	}

	switch action {
	case "install":
		return winStandaloneServiceInstall(*name, *configPath, *startNow, stdout, stderr)
	case "uninstall":
		if err := winnode.UninstallService(*name); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux service uninstall:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Uninstalled Windows service %q\n", *name)
		return 0
	case "start", "stop", "pause", "continue":
		if err := winnode.ControlService(*name, action); err != nil {
			_, _ = fmt.Fprintf(stderr, "webmux service %s: %v\n", action, err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Service %q: %s complete\n", *name, action)
		return 0
	case "status":
		state, err := winnode.ServiceStatus(*name)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux service status:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", *name, state)
		return 0
	case "run":
		return winStandaloneServiceRun(*name, *configPath, stdout, stderr)
	default:
		printWinStandaloneServiceUsage(stderr)
		return 2
	}
}

func printWinStandaloneServiceUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  webmux service install [--config <path>] [--name WebMux] [--start]")
	_, _ = fmt.Fprintln(w, "  webmux service uninstall [--name WebMux]")
	_, _ = fmt.Fprintln(w, "  webmux service <start|stop|pause|continue|status> [--name WebMux]")
	_, _ = fmt.Fprintln(w, "  webmux service run [--config <path>] [--name WebMux]")
}

func resolveStandaloneConfigPath(raw string) (string, error) {
	if raw == "" {
		raw = config.DefaultPath()
	}
	expanded, err := pathutil.Expand(raw)
	if err != nil {
		return "", err
	}
	return filepath.Abs(expanded)
}

func winStandaloneServiceInstall(name, configPath string, startNow bool, stdout, stderr io.Writer) int {
	absCfg, err := resolveStandaloneConfigPath(configPath)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux service install:", err)
		return 1
	}
	if _, err := ensureDefaultConfig(absCfg); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux service install: initialize config:", err)
		return 1
	}
	cfg, err := config.Load(absCfg, true)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux service install: load config:", err)
		return 1
	}
	if err := cfg.Validate(); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux service install: invalid config:", err)
		return 1
	}
	exePath, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux service install: locate executable:", err)
		return 1
	}
	display := "WebMux Terminal Service"
	if name != defaultWinStandaloneServiceName {
		display = fmt.Sprintf("WebMux Terminal Service (%s)", name)
	}
	const desc = "WebMux persistent web terminal and session service"
	svcArgs := []string{"service", "run", "--config", absCfg}
	if name != defaultWinStandaloneServiceName {
		svcArgs = append(svcArgs, "--name", name)
	}
	if err := winnode.InstallService(name, display, desc, exePath, svcArgs); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux service install:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Installed Windows service %q (LocalSystem, automatic start)\n", name)
	if startNow {
		if err := winnode.ControlService(name, "start"); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux service start:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Started Windows service %q\n", name)
	}
	return 0
}

func winStandaloneServiceRun(name, configPath string, stdout, stderr io.Writer) int {
	absCfg := ""
	if configPath != "" {
		var err error
		absCfg, err = resolveStandaloneConfigPath(configPath)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux service run:", err)
			return 1
		}
	}
	if isSvc, err := winnode.IsWindowsService(); err == nil && isSvc {
		if err := winnode.RunService(name, func(ctx context.Context) error {
			return runWinStandaloneServe(ctx, absCfg, stdout)
		}, nil); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux service run:", err)
			return 1
		}
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runWinStandaloneServe(ctx, absCfg, stdout); err != nil && ctx.Err() == nil {
		_, _ = fmt.Fprintln(stderr, "webmux service run:", err)
		return 1
	}
	return 0
}

func runWinStandaloneServe(ctx context.Context, absConfig string, stdout io.Writer) error {
	var loadArgs []string
	if absConfig != "" {
		loadArgs = []string{"--config", absConfig}
	}
	c, err := loadConfig(loadArgs)
	if err != nil {
		return err
	}
	defer c.closeSettings()
	if c.LogFile != "" {
		if err := redirectOutput(c.LogFile); err != nil {
			return fmt.Errorf("log file: %w", err)
		}
	}
	applyLaunchEnv()
	return serve(ctx, c, stdout)
}
