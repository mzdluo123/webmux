//go:build windows

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
)

// multiServiceDispatch routes Windows cluster node and worker subcommands
// without exposing any Linux-only gateway, launcher, or coordinator commands.
func multiServiceDispatch(args []string, stdout, stderr io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "fleet-node":
		return winClusterNodeDispatch(args, stdout, stderr), true
	case "fleet-controller":
		return winClusterControllerDispatch(args, stdout, stderr), true
	case "service":
		return winStandaloneServiceDispatch(args, stdout, stderr), true
	case "win-setup":
		return winSetupDispatch(args, stdout, stderr), true
	case "multi-worker":
		return winMultiWorkerDispatch(args, stderr), true
	default:
		return 0, false
	}
}

func winClusterNodeDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) >= 2 && args[1] == "service" {
		return winClusterNodeServiceDispatch(args[2:], stdout, stderr)
	}
	flags := flag.NewFlagSet("webmux fleet-node", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { printWinFleetNodeUsage(stderr) }
	path := flags.String("config", "", "absolute path to node JSON configuration")
	name := flags.String("name", "", "Windows service name when running under SCM")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 || *path == "" {
		printWinFleetNodeUsage(stderr)
		return 2
	}
	absPath, err := filepath.Abs(*path)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node:", err)
		return 1
	}
	if err := runWinClusterNodeEntry(*name, absPath); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node:", err)
		return 1
	}
	return 0
}

func printWinFleetNodeUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  webmux fleet-node --config <path> [--name WebMuxNode]")
	_, _ = fmt.Fprintln(w, "  webmux fleet-node service <install|uninstall|start|stop|pause|continue|status> [flags]")
}

func printWinFleetServiceUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  webmux fleet-node service install --config <path> [--name WebMuxNode] [--start]")
	_, _ = fmt.Fprintln(w, "  webmux fleet-node service uninstall [--name WebMuxNode]")
	_, _ = fmt.Fprintln(w, "  webmux fleet-node service <start|stop|pause|continue|status> [--name WebMuxNode]")
}

func winClusterNodeServiceDispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printWinFleetServiceUsage(stdout)
		return 0
	}
	action := strings.ToLower(args[0])
	flags := flag.NewFlagSet("webmux fleet-node service "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { printWinFleetServiceUsage(stderr) }
	name := flags.String("name", winnode.DefaultServiceName, "Windows service name")
	var configPath *string
	var startNow *bool
	if action == "install" {
		configPath = flags.String("config", "", "path to cluster node JSON configuration")
		startNow = flags.Bool("start", false, "start the service immediately after installation")
	}
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil || flags.NArg() != 0 {
		printWinFleetServiceUsage(stderr)
		return 2
	}

	switch action {
	case "install":
		return winClusterServiceInstall(*name, *configPath, *startNow, stdout, stderr)
	case "uninstall":
		if err := winnode.UninstallService(*name); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-node service uninstall:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Uninstalled Windows service %q\n", *name)
		return 0
	case "start", "stop", "pause", "continue":
		if err := winnode.ControlService(*name, action); err != nil {
			_, _ = fmt.Fprintf(stderr, "webmux fleet-node service %s: %v\n", action, err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Service %q: %s complete\n", *name, action)
		return 0
	case "status":
		state, err := winnode.ServiceStatus(*name)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-node service status:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", *name, state)
		return 0
	default:
		printWinFleetServiceUsage(stderr)
		return 2
	}
}

func winClusterServiceInstall(name, configPath string, startNow bool, stdout, stderr io.Writer) int {
	if configPath == "" {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install: --config is required")
		return 2
	}
	absCfg, err := filepath.Abs(configPath)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install:", err)
		return 1
	}
	b, err := readWinNodeFile(absCfg, maxClusterNodeConfigBytes)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install: read config:", err)
		return 1
	}
	if _, err := parseClusterNode(b); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install: invalid config:", err)
		return 1
	}
	exePath, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install: locate executable:", err)
		return 1
	}
	display := "WebMux Cluster Node"
	if name != winnode.DefaultServiceName {
		display = fmt.Sprintf("WebMux Cluster Node (%s)", name)
	}
	const desc = "WebMux NAT-tolerant outbound WSS cluster node"
	if err := winnode.InstallService(name, display, desc, exePath, buildWinClusterNodeServiceArgs(name, absCfg)); err != nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Installed Windows service %q (LocalSystem, automatic start)\n", name)
	if startNow {
		if err := winnode.ControlService(name, "start"); err != nil {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-node service start:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Started Windows service %q\n", name)
	}
	return 0
}

func buildWinClusterNodeServiceArgs(name, absCfg string) []string {
	args := []string{"fleet-node", "--config", absCfg}
	if strings.TrimSpace(name) != "" && name != winnode.DefaultServiceName {
		args = append(args, "--name", name)
	}
	return args
}
