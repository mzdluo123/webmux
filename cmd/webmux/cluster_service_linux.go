//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

const (
	defaultClusterServiceName = "webmux-node"
	clusterServiceUsage       = `Usage: webmux fleet-node service <command> [options]

Commands:
  install    --config <path> [--name webmux-node]
  uninstall  [--name webmux-node]
  start      [--name webmux-node]
  stop       [--name webmux-node]
  restart    [--name webmux-node]
  status     [--name webmux-node]
`
)

var clusterServiceNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type clusterInitSystem int

const (
	clusterInitUnknown clusterInitSystem = iota
	clusterInitSystemd
	clusterInitProcd
)

type clusterServiceRunner func(ctx context.Context, stdout, stderr io.Writer, name string, args ...string) error

type clusterServiceEnv struct {
	systemdRunDir  string
	systemdUnitDir string
	procdRCCommon  string
	procdInitDir   string
	executable     func() (string, error)
	lookupUser     func(uid string) (string, error)
	run            clusterServiceRunner
}

func defaultClusterServiceEnv() clusterServiceEnv {
	return clusterServiceEnv{
		systemdRunDir:  "/run/systemd/system",
		systemdUnitDir: "/etc/systemd/system",
		procdRCCommon:  "/etc/rc.common",
		procdInitDir:   "/etc/init.d",
		executable:     resolveClusterServiceExecutable,
		lookupUser:     lookupClusterServiceUsername,
		run:            runClusterServiceCommand,
	}
}

func resolveClusterServiceExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && filepath.IsAbs(resolved) {
		return filepath.Clean(resolved), nil
	}
	return filepath.Clean(exe), nil
}

func lookupClusterServiceUsername(uid string) (string, error) {
	u, err := user.LookupId(uid)
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

func runClusterServiceCommand(ctx context.Context, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func clusterServiceDispatch(args []string, stdout, stderr io.Writer) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return runClusterService(ctx, defaultClusterServiceEnv(), args, stdout, stderr)
}

func runClusterService(ctx context.Context, env clusterServiceEnv, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = io.WriteString(stdout, clusterServiceUsage)
		return 0
	}
	action := args[0]
	switch action {
	case "install", "uninstall", "start", "stop", "restart", "status":
	default:
		_, _ = fmt.Fprintf(stderr, "webmux fleet-node service: unknown command %q\n%s", action, clusterServiceUsage)
		return 2
	}

	flags := flag.NewFlagSet("webmux fleet-node service "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	var serviceName, configPath string
	flags.StringVar(&serviceName, "name", defaultClusterServiceName, "service name")
	if action == "install" {
		flags.StringVar(&configPath, "config", "", "absolute path to node JSON configuration")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "webmux fleet-node service %s: unexpected argument %q\n", action, flags.Arg(0))
		return 2
	}
	if err := validateClusterServiceName(serviceName); err != nil {
		_, _ = fmt.Fprintf(stderr, "webmux fleet-node service %s: %v\n", action, err)
		return 2
	}

	var err error
	switch action {
	case "install":
		if configPath == "" {
			_, _ = fmt.Fprintln(stderr, "webmux fleet-node service install: --config is required")
			return 2
		}
		err = env.install(ctx, serviceName, configPath, stdout, stderr)
	case "uninstall":
		err = env.uninstall(ctx, serviceName, stdout, stderr)
	case "start", "stop", "restart", "status":
		err = env.control(ctx, action, serviceName, stdout, stderr)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "webmux fleet-node service %s: %v\n", action, err)
		return 1
	}
	return 0
}

func validateClusterServiceName(name string) error {
	if !clusterServiceNameRe.MatchString(name) {
		return fmt.Errorf("invalid service name %q: must match %s", name, clusterServiceNameRe.String())
	}
	return nil
}

func (e clusterServiceEnv) detectInitSystem() (clusterInitSystem, error) {
	if info, err := os.Stat(e.systemdRunDir); err == nil && info.IsDir() {
		return clusterInitSystemd, nil
	}
	if _, err := os.Stat(e.procdRCCommon); err == nil {
		return clusterInitProcd, nil
	}
	return clusterInitUnknown, fmt.Errorf(
		"unsupported init system: neither systemd (%s) nor OpenWrt procd (%s) was detected",
		e.systemdRunDir,
		e.procdRCCommon,
	)
}

func (e clusterServiceEnv) install(ctx context.Context, name, configPath string, stdout, stderr io.Writer) error {
	if !filepath.IsAbs(configPath) {
		return fmt.Errorf("config path %q must be absolute", configPath)
	}
	absConfig := filepath.Clean(configPath)
	if !cleanAbsPath(absConfig) {
		return fmt.Errorf("config path %q must be a clean absolute file path", configPath)
	}
	info, err := os.Stat(absConfig)
	if err != nil {
		return fmt.Errorf("stat config %s: %w", absConfig, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("config %s must be a regular file", absConfig)
	}
	if info.Size() > maxClusterNodeConfigBytes {
		return fmt.Errorf("config %s exceeds maximum size (%d bytes)", absConfig, maxClusterNodeConfigBytes)
	}
	raw, err := os.ReadFile(absConfig)
	if err != nil {
		return fmt.Errorf("read config %s: %w", absConfig, err)
	}
	cfg, err := parseClusterNode(raw)
	if err != nil {
		return fmt.Errorf("parse node config %s: %w", absConfig, err)
	}

	initSys, err := e.detectInitSystem()
	if err != nil {
		return err
	}
	exePath, err := e.executable()
	if err != nil {
		return err
	}
	if !cleanAbsPath(exePath) {
		return fmt.Errorf("executable path %q must be absolute", exePath)
	}

	switch initSys {
	case clusterInitSystemd:
		owner := e.configOwner(info)
		return e.installSystemd(ctx, name, exePath, absConfig, cfg, owner, stdout, stderr)
	case clusterInitProcd:
		return e.installProcd(ctx, name, exePath, absConfig, cfg, stdout, stderr)
	default:
		return errors.New("unsupported init system")
	}
}

func (e clusterServiceEnv) configOwner(info os.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || e.lookupUser == nil {
		return "root"
	}
	name, err := e.lookupUser(strconv.FormatUint(uint64(st.Uid), 10))
	if err != nil || name == "" || strings.ContainsAny(name, " \t\r\n") {
		return "root"
	}
	return name
}

func (e clusterServiceEnv) installSystemd(
	ctx context.Context,
	name, exePath, absConfig string,
	cfg clusterNodeConfig,
	owner string,
	stdout, stderr io.Writer,
) error {
	unitName := name + ".service"
	unitPath := filepath.Join(e.systemdUnitDir, unitName)
	content := renderSystemdUnit(exePath, absConfig, cfg, owner)
	if err := os.WriteFile(unitPath, content, 0o644); err != nil {
		return fmt.Errorf("write systemd unit %s: %w", unitPath, err)
	}
	if err := e.run(ctx, stdout, stderr, "systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	if err := e.run(ctx, stdout, stderr, "systemctl", "enable", "--now", unitName); err != nil {
		return fmt.Errorf("systemctl enable --now %s: %w", unitName, err)
	}
	_, _ = fmt.Fprintf(stdout, "Installed systemd service %s (%s)\n", unitName, unitPath)
	return nil
}

func (e clusterServiceEnv) installProcd(
	ctx context.Context,
	name, exePath, absConfig string,
	cfg clusterNodeConfig,
	stdout, stderr io.Writer,
) error {
	scriptPath := filepath.Join(e.procdInitDir, name)
	content := renderProcdScript(exePath, absConfig, cfg)
	if err := os.WriteFile(scriptPath, content, 0o755); err != nil {
		return fmt.Errorf("write procd init script %s: %w", scriptPath, err)
	}
	if err := os.Chmod(scriptPath, 0o755); err != nil {
		return fmt.Errorf("chmod procd init script %s: %w", scriptPath, err)
	}
	if err := e.run(ctx, stdout, stderr, scriptPath, "enable"); err != nil {
		return fmt.Errorf("%s enable: %w", scriptPath, err)
	}
	if err := e.run(ctx, stdout, stderr, scriptPath, "start"); err != nil {
		return fmt.Errorf("%s start: %w", scriptPath, err)
	}
	_, _ = fmt.Fprintf(stdout, "Installed procd service %s (%s)\n", name, scriptPath)
	return nil
}

func (e clusterServiceEnv) uninstall(ctx context.Context, name string, stdout, stderr io.Writer) error {
	initSys, err := e.detectInitSystem()
	if err != nil {
		return err
	}
	switch initSys {
	case clusterInitSystemd:
		unitName := name + ".service"
		unitPath := filepath.Join(e.systemdUnitDir, unitName)
		// Best-effort stop/disable: unit may already be stopped or not loaded.
		_ = e.run(ctx, stdout, stderr, "systemctl", "disable", "--now", unitName)
		if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove systemd unit %s: %w", unitPath, err)
		}
		if err := e.run(ctx, stdout, stderr, "systemctl", "daemon-reload"); err != nil {
			return fmt.Errorf("systemctl daemon-reload: %w", err)
		}
		_, _ = fmt.Fprintf(stdout, "Uninstalled systemd service %s\n", unitName)
		return nil
	case clusterInitProcd:
		scriptPath := filepath.Join(e.procdInitDir, name)
		// Best-effort stop/disable: service may already be stopped or disabled.
		_ = e.run(ctx, stdout, stderr, scriptPath, "stop")
		_ = e.run(ctx, stdout, stderr, scriptPath, "disable")
		if err := os.Remove(scriptPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove procd init script %s: %w", scriptPath, err)
		}
		_, _ = fmt.Fprintf(stdout, "Uninstalled procd service %s\n", name)
		return nil
	default:
		return errors.New("unsupported init system")
	}
}

func (e clusterServiceEnv) control(ctx context.Context, action, name string, stdout, stderr io.Writer) error {
	initSys, err := e.detectInitSystem()
	if err != nil {
		return err
	}
	switch initSys {
	case clusterInitSystemd:
		unitName := name + ".service"
		if err := e.run(ctx, stdout, stderr, "systemctl", action, unitName); err != nil {
			return fmt.Errorf("systemctl %s %s: %w", action, unitName, err)
		}
		return nil
	case clusterInitProcd:
		scriptPath := filepath.Join(e.procdInitDir, name)
		if err := e.run(ctx, stdout, stderr, scriptPath, action); err != nil {
			return fmt.Errorf("%s %s: %w", scriptPath, action, err)
		}
		return nil
	default:
		return errors.New("unsupported init system")
	}
}

func renderSystemdUnit(exePath, absConfig string, cfg clusterNodeConfig, owner string) []byte {
	var b strings.Builder
	descID := strings.NewReplacer("\r", "", "\n", "").Replace(cfg.ID)
	b.WriteString("[Unit]\n")
	b.WriteString("Description=WebMux cluster node (" + descID + ")\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n\n")

	b.WriteString("[Service]\n")
	b.WriteString("ExecStart=" + systemdArg(exePath) + " fleet-node --config " + systemdArg(absConfig) + "\n")
	if cfg.Mode == "multi-user" {
		b.WriteString("User=webmux-gateway\n")
		b.WriteString("Group=webmux-gateway\n")
		b.WriteString("NoNewPrivileges=yes\n")
		b.WriteString("PrivateTmp=yes\n")
	} else {
		if owner == "" {
			owner = "root"
		}
		b.WriteString("User=" + owner + "\n")
		if cfg.Shell != "" {
			b.WriteString("Environment=" + systemdArg("SHELL="+cfg.Shell) + "\n")
		}
	}
	b.WriteString("Restart=always\n")
	b.WriteString("RestartSec=5\n\n")

	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=multi-user.target\n")
	return []byte(b.String())
}

func renderProcdScript(exePath, absConfig string, cfg clusterNodeConfig) []byte {
	var b strings.Builder
	b.WriteString("#!/bin/sh /etc/rc.common\n\n")
	b.WriteString("START=95\n")
	b.WriteString("USE_PROCD=1\n\n")
	b.WriteString("start_service() {\n")
	b.WriteString("\tprocd_open_instance\n")
	b.WriteString("\tprocd_set_param command " + shellArg(exePath) + " fleet-node --config " + shellArg(absConfig) + "\n")
	if cfg.Mode == "multi-user" {
		b.WriteString("\tprocd_set_param user webmux-gateway\n")
	} else if cfg.Shell != "" {
		b.WriteString("\tprocd_set_param env " + shellArg("SHELL="+cfg.Shell) + "\n")
	}
	b.WriteString("\tprocd_set_param respawn\n")
	b.WriteString("\tprocd_set_param stdout 1\n")
	b.WriteString("\tprocd_set_param stderr 1\n")
	b.WriteString("\tprocd_close_instance\n")
	b.WriteString("}\n")
	return []byte(b.String())
}

func systemdArg(value string) string {
	if !strings.ContainsAny(value, " \t\r\n\"'\\$%") {
		return value
	}
	replacer := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	return "\"" + replacer.Replace(value) + "\""
}

func shellArg(value string) string {
	if value != "" && isSafeShellToken(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func isSafeShellToken(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		safe := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '/' || c == '.' || c == '_' || c == '-' || c == ':' || c == '=' || c == '+' || c == '@'
		if !safe {
			return false
		}
	}
	return true
}
