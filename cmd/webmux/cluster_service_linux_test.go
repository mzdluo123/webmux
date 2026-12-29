//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type recordedServiceCmd struct {
	name string
	args []string
}

func newFakeSystemdEnv(t *testing.T, owner string, runner clusterServiceRunner) (clusterServiceEnv, string) {
	t.Helper()
	root := t.TempDir()
	runDir := filepath.Join(root, "run", "systemd", "system")
	unitDir := filepath.Join(root, "etc", "systemd", "system")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := clusterServiceEnv{
		systemdRunDir:  runDir,
		systemdUnitDir: unitDir,
		procdRCCommon:  filepath.Join(root, "etc", "rc.common"),
		procdInitDir:   filepath.Join(root, "etc", "init.d"),
		executable:     func() (string, error) { return "/usr/local/bin/webmux", nil },
		lookupUser: func(string) (string, error) {
			if owner == "" {
				return "", errors.New("unknown uid")
			}
			return owner, nil
		},
		run: runner,
	}
	return env, unitDir
}

func newFakeProcdEnv(t *testing.T, runner clusterServiceRunner) (clusterServiceEnv, string) {
	t.Helper()
	root := t.TempDir()
	etcDir := filepath.Join(root, "etc")
	initDir := filepath.Join(etcDir, "init.d")
	if err := os.MkdirAll(initDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rcCommon := filepath.Join(etcDir, "rc.common")
	if err := os.WriteFile(rcCommon, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := clusterServiceEnv{
		systemdRunDir:  filepath.Join(root, "run", "systemd", "system"),
		systemdUnitDir: filepath.Join(etcDir, "systemd", "system"),
		procdRCCommon:  rcCommon,
		procdInitDir:   initDir,
		executable:     func() (string, error) { return "/usr/bin/webmux", nil },
		lookupUser:     func(string) (string, error) { return "root", nil },
		run:            runner,
	}
	return env, initDir
}

func writeTestClusterConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "node.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const validSingleUserNodeJSON = `{
  "version": 1,
  "mode": "single-user",
  "node_id": "lab-box",
  "controller_origin": "https://hub.example.test",
  "base_path": "/webmux",
  "shell": "/bin/zsh"
}`

const validSingleUserNoShellJSON = `{
  "version": 1,
  "mode": "single-user",
  "node_id": "lab-minimal",
  "controller_origin": "https://hub.example.test",
  "base_path": ""
}`

const validMultiUserNodeJSON = `{
  "version": 1,
  "mode": "multi-user",
  "node_id": "prod-multi-1",
  "controller_origin": "https://hub.example.test",
  "base_path": "",
  "launcher_socket": "/run/webmux/launcher.sock",
  "worker_dir": "/run/webmux/workers",
  "oidc": {
    "issuer": "https://idp.example.test",
    "subject_bindings": [
      {
        "sub": "user-1",
        "username_claim": "alice",
        "linux_username": "alice",
        "uid": 1000,
        "gid": 1000
      }
    ]
  }
}`

func TestClusterServiceHelpAndDispatch(t *testing.T) {
	var out, errOut bytes.Buffer
	code, handled := multiServiceDispatch([]string{"fleet-node", "service", "--help"}, &out, &errOut)
	if !handled || code != 0 || !strings.Contains(out.String(), "webmux fleet-node service") || errOut.Len() != 0 {
		t.Fatalf("dispatch help: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errOut.String())
	}

	env, _ := newFakeSystemdEnv(t, "root", func(context.Context, io.Writer, io.Writer, string, ...string) error {
		t.Fatal("command runner should not be called for usage/help paths")
		return nil
	})

	tests := []struct {
		name     string
		give     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{name: "no args", give: nil, wantCode: 0, wantOut: "Usage: webmux fleet-node service"},
		{name: "short help", give: []string{"-h"}, wantCode: 0, wantOut: "Usage: webmux fleet-node service"},
		{name: "install help", give: []string{"install", "--help"}, wantCode: 0, wantErr: "-config"},
		{name: "status help", give: []string{"status", "-h"}, wantCode: 0, wantErr: "-name"},
		{name: "unknown command", give: []string{"reload"}, wantCode: 2, wantErr: "unknown command"},
		{name: "missing config", give: []string{"install"}, wantCode: 2, wantErr: "--config is required"},
		{name: "unexpected positional arg", give: []string{"status", "extra"}, wantCode: 2, wantErr: "unexpected argument"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := runClusterService(context.Background(), env, tt.give, &stdout, &stderr)
			if got != tt.wantCode {
				t.Fatalf("code = %d, want %d (stdout=%q stderr=%q)", got, tt.wantCode, stdout.String(), stderr.String())
			}
			if tt.wantOut != "" && !strings.Contains(stdout.String(), tt.wantOut) {
				t.Fatalf("stdout = %q, want substring %q", stdout.String(), tt.wantOut)
			}
			if tt.wantErr != "" && !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", stderr.String(), tt.wantErr)
			}
		})
	}
}

func TestClusterServiceNameValidation(t *testing.T) {
	tests := []struct {
		give string
		want bool
	}{
		{give: "webmux-node", want: true},
		{give: "a", want: true},
		{give: "Node_01.edge-2", want: true},
		{give: strings.Repeat("a", 64), want: true},
		{give: "", want: false},
		{give: "-leading-dash", want: false},
		{give: ".leading-dot", want: false},
		{give: "_leading-underscore", want: false},
		{give: "../escape", want: false},
		{give: "dir/name", want: false},
		{give: "has space", want: false},
		{give: "bad;cmd", want: false},
		{give: strings.Repeat("a", 65), want: false},
	}

	for _, tt := range tests {
		err := validateClusterServiceName(tt.give)
		if (err == nil) != tt.want {
			t.Errorf("validateClusterServiceName(%q) err=%v, wantValid=%v", tt.give, err, tt.want)
		}
	}

	cfgPath := writeTestClusterConfig(t, validSingleUserNodeJSON)
	env, _ := newFakeSystemdEnv(t, "alice", func(context.Context, io.Writer, io.Writer, string, ...string) error {
		t.Fatal("command runner should not run on invalid service name")
		return nil
	})
	for _, args := range [][]string{
		{"install", "--config", cfgPath, "--name", "../bad"},
		{"uninstall", "--name", "-bad"},
		{"status", "--name", "bad name"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runClusterService(context.Background(), env, args, &stdout, &stderr); code != 2 {
			t.Fatalf("args %v: code=%d, want 2 (stderr=%q)", args, code, stderr.String())
		}
	}
}

func TestClusterServiceInvalidConfigRejection(t *testing.T) {
	env, unitDir := newFakeSystemdEnv(t, "alice", func(context.Context, io.Writer, io.Writer, string, ...string) error {
		t.Fatal("command runner should not run on invalid config")
		return nil
	})

	badJSON := writeTestClusterConfig(t, `{not valid json`)
	wrongMode := writeTestClusterConfig(t, `{"version":1,"mode":"hybrid","node_id":"n1","controller_origin":"https://hub.example.test"}`)
	missingOIDC := writeTestClusterConfig(t, `{"version":1,"mode":"multi-user","node_id":"n1","controller_origin":"https://hub.example.test","launcher_socket":"/run/l.sock","worker_dir":"/run/w"}`)
	dirPath := t.TempDir()

	tests := []struct {
		name    string
		give    string
		wantErr string
	}{
		{name: "relative path", give: "relative/node.json", wantErr: "must be absolute"},
		{name: "root path", give: "/", wantErr: "clean absolute file path"},
		{name: "missing file", give: filepath.Join(t.TempDir(), "missing.json"), wantErr: "stat config"},
		{name: "directory path", give: dirPath, wantErr: "regular file"},
		{name: "malformed json", give: badJSON, wantErr: "parse node config"},
		{name: "invalid mode", give: wrongMode, wantErr: "parse node config"},
		{name: "invalid multi-user", give: missingOIDC, wantErr: "parse node config"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runClusterService(context.Background(), env, []string{"install", "--config", tt.give}, &stdout, &stderr)
			if code != 1 {
				t.Fatalf("code = %d, want 1 (stderr=%q)", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", stderr.String(), tt.wantErr)
			}
			entries, err := os.ReadDir(unitDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("expected no unit files created, got %d", len(entries))
			}
		})
	}
}

func TestClusterServiceUnsupportedInitSystem(t *testing.T) {
	root := t.TempDir()
	env := clusterServiceEnv{
		systemdRunDir:  filepath.Join(root, "no-systemd"),
		systemdUnitDir: filepath.Join(root, "etc", "systemd", "system"),
		procdRCCommon:  filepath.Join(root, "no-rc-common"),
		procdInitDir:   filepath.Join(root, "etc", "init.d"),
		executable:     func() (string, error) { return "/usr/local/bin/webmux", nil },
		lookupUser:     func(string) (string, error) { return "root", nil },
		run: func(context.Context, io.Writer, io.Writer, string, ...string) error {
			t.Fatal("command runner should not run when no init system is detected")
			return nil
		},
	}
	cfgPath := writeTestClusterConfig(t, validSingleUserNodeJSON)

	for _, args := range [][]string{
		{"install", "--config", cfgPath},
		{"uninstall"},
		{"status"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runClusterService(context.Background(), env, args, &stdout, &stderr); code != 1 {
			t.Fatalf("args %v: code=%d, want 1", args, code)
		}
		if !strings.Contains(stderr.String(), "systemd") || !strings.Contains(stderr.String(), "procd") {
			t.Fatalf("args %v: stderr=%q, want both systemd and procd mentioned", args, stderr.String())
		}
	}
}

func TestClusterServiceSystemdSingleUser(t *testing.T) {
	var cmds []recordedServiceCmd
	var failDisable bool
	env, unitDir := newFakeSystemdEnv(t, "alice", func(_ context.Context, stdout, _ io.Writer, name string, args ...string) error {
		cmds = append(cmds, recordedServiceCmd{name: name, args: append([]string(nil), args...)})
		if failDisable && len(args) >= 1 && args[0] == "disable" {
			return errors.New("unit not loaded")
		}
		if len(args) >= 1 && args[0] == "status" {
			_, _ = fmt.Fprintln(stdout, "active (running)")
		}
		return nil
	})

	cfgPath := writeTestClusterConfig(t, validSingleUserNodeJSON)

	var stdout, stderr bytes.Buffer
	if code := runClusterService(context.Background(), env, []string{"install", "--config", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("install failed: code=%d stderr=%q", code, stderr.String())
	}

	unitPath := filepath.Join(unitDir, "webmux-node.service")
	raw, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit file: %v", err)
	}
	unit := string(raw)
	for _, want := range []string{
		"[Unit]",
		"Description=WebMux cluster node (lab-box)",
		"After=network-online.target",
		"Wants=network-online.target",
		"[Service]",
		"ExecStart=/usr/local/bin/webmux fleet-node --config " + cfgPath,
		"User=alice",
		"Environment=SHELL=/bin/zsh",
		"Restart=always",
		"RestartSec=5",
		"[Install]",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %q:\n%s", want, unit)
		}
	}
	for _, unwanted := range []string{"Group=webmux-gateway", "NoNewPrivileges=yes", "PrivateTmp=yes"} {
		if strings.Contains(unit, unwanted) {
			t.Errorf("single-user unit unexpectedly contains %q:\n%s", unwanted, unit)
		}
	}

	wantInstallCmds := []recordedServiceCmd{
		{name: "systemctl", args: []string{"daemon-reload"}},
		{name: "systemctl", args: []string{"enable", "--now", "webmux-node.service"}},
	}
	if !reflect.DeepEqual(cmds, wantInstallCmds) {
		t.Fatalf("install commands = %#v, want %#v", cmds, wantInstallCmds)
	}

	// Control actions delegate cleanly to systemctl.
	cmds = nil
	for _, action := range []string{"start", "stop", "restart", "status"} {
		stdout.Reset()
		stderr.Reset()
		if code := runClusterService(context.Background(), env, []string{action}, &stdout, &stderr); code != 0 {
			t.Fatalf("%s failed: code=%d stderr=%q", action, code, stderr.String())
		}
		if action == "status" && !strings.Contains(stdout.String(), "active (running)") {
			t.Fatalf("status stdout = %q, want systemctl output", stdout.String())
		}
	}
	wantControlCmds := []recordedServiceCmd{
		{name: "systemctl", args: []string{"start", "webmux-node.service"}},
		{name: "systemctl", args: []string{"stop", "webmux-node.service"}},
		{name: "systemctl", args: []string{"restart", "webmux-node.service"}},
		{name: "systemctl", args: []string{"status", "webmux-node.service"}},
	}
	if !reflect.DeepEqual(cmds, wantControlCmds) {
		t.Fatalf("control commands = %#v, want %#v", cmds, wantControlCmds)
	}

	// Uninstall ignores disable --now failure, removes unit file, and reloads daemon.
	cmds = nil
	failDisable = true
	stdout.Reset()
	stderr.Reset()
	if code := runClusterService(context.Background(), env, []string{"uninstall"}, &stdout, &stderr); code != 0 {
		t.Fatalf("uninstall failed: code=%d stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(unitPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unit file still exists after uninstall: err=%v", err)
	}
	wantUninstallCmds := []recordedServiceCmd{
		{name: "systemctl", args: []string{"disable", "--now", "webmux-node.service"}},
		{name: "systemctl", args: []string{"daemon-reload"}},
	}
	if !reflect.DeepEqual(cmds, wantUninstallCmds) {
		t.Fatalf("uninstall commands = %#v, want %#v", cmds, wantUninstallCmds)
	}
}

func TestClusterServiceSystemdSingleUserFallbackRootNoShell(t *testing.T) {
	env, unitDir := newFakeSystemdEnv(t, "", func(context.Context, io.Writer, io.Writer, string, ...string) error {
		return nil
	})
	cfgPath := writeTestClusterConfig(t, validSingleUserNoShellJSON)

	var stdout, stderr bytes.Buffer
	if code := runClusterService(context.Background(), env, []string{"install", "--config", cfgPath, "--name", "lab-node"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install failed: code=%d stderr=%q", code, stderr.String())
	}
	raw, err := os.ReadFile(filepath.Join(unitDir, "lab-node.service"))
	if err != nil {
		t.Fatal(err)
	}
	unit := string(raw)
	if !strings.Contains(unit, "User=root\n") {
		t.Fatalf("expected User=root fallback, got:\n%s", unit)
	}
	if strings.Contains(unit, "Environment=SHELL=") {
		t.Fatalf("expected no Environment=SHELL line when shell is omitted, got:\n%s", unit)
	}
}

func TestClusterServiceSystemdMultiUser(t *testing.T) {
	var cmds []recordedServiceCmd
	env, unitDir := newFakeSystemdEnv(t, "alice", func(_ context.Context, _, _ io.Writer, name string, args ...string) error {
		cmds = append(cmds, recordedServiceCmd{name: name, args: append([]string(nil), args...)})
		return nil
	})
	// Even if procd /etc/rc.common also exists, systemd must win.
	if err := os.WriteFile(env.procdRCCommon, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := writeTestClusterConfig(t, validMultiUserNodeJSON)

	var stdout, stderr bytes.Buffer
	code := runClusterService(context.Background(), env, []string{"install", "--config", cfgPath, "--name", "webmux-multi"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("install failed: code=%d stderr=%q", code, stderr.String())
	}
	raw, err := os.ReadFile(filepath.Join(unitDir, "webmux-multi.service"))
	if err != nil {
		t.Fatal(err)
	}
	unit := string(raw)
	for _, want := range []string{
		"Description=WebMux cluster node (prod-multi-1)",
		"ExecStart=/usr/local/bin/webmux fleet-node --config " + cfgPath,
		"User=webmux-gateway",
		"Group=webmux-gateway",
		"NoNewPrivileges=yes",
		"PrivateTmp=yes",
		"Restart=always",
		"RestartSec=5",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("multi-user unit missing %q:\n%s", want, unit)
		}
	}
	wantCmds := []recordedServiceCmd{
		{name: "systemctl", args: []string{"daemon-reload"}},
		{name: "systemctl", args: []string{"enable", "--now", "webmux-multi.service"}},
	}
	if !reflect.DeepEqual(cmds, wantCmds) {
		t.Fatalf("commands = %#v, want %#v", cmds, wantCmds)
	}
}

func TestClusterServiceProcdLifecycle(t *testing.T) {
	var cmds []recordedServiceCmd
	var failStop bool
	env, initDir := newFakeProcdEnv(t, func(_ context.Context, stdout, _ io.Writer, name string, args ...string) error {
		cmds = append(cmds, recordedServiceCmd{name: name, args: append([]string(nil), args...)})
		if failStop && len(args) == 1 && args[0] == "stop" {
			return errors.New("not running")
		}
		if len(args) == 1 && args[0] == "status" {
			_, _ = fmt.Fprintln(stdout, "running")
		}
		return nil
	})
	cfgPath := writeTestClusterConfig(t, validSingleUserNoShellJSON)

	var stdout, stderr bytes.Buffer
	code := runClusterService(context.Background(), env, []string{"install", "--config", cfgPath, "--name", "webmux-edge"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("install failed: code=%d stderr=%q", code, stderr.String())
	}

	scriptPath := filepath.Join(initDir, "webmux-edge")
	info, err := os.Stat(scriptPath)
	if err != nil {
		t.Fatalf("stat init script: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("init script mode = %#o, want 0755", info.Mode().Perm())
	}
	raw, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	for _, want := range []string{
		"#!/bin/sh /etc/rc.common",
		"START=95",
		"USE_PROCD=1",
		"procd_open_instance",
		"procd_set_param command /usr/bin/webmux fleet-node --config " + cfgPath,
		"procd_set_param respawn",
		"procd_set_param stdout 1",
		"procd_set_param stderr 1",
		"procd_close_instance",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("procd script missing %q:\n%s", want, script)
		}
	}

	wantInstallCmds := []recordedServiceCmd{
		{name: scriptPath, args: []string{"enable"}},
		{name: scriptPath, args: []string{"start"}},
	}
	if !reflect.DeepEqual(cmds, wantInstallCmds) {
		t.Fatalf("install commands = %#v, want %#v", cmds, wantInstallCmds)
	}

	// Control commands.
	cmds = nil
	for _, action := range []string{"start", "stop", "restart", "status"} {
		stdout.Reset()
		stderr.Reset()
		if code := runClusterService(context.Background(), env, []string{action, "--name", "webmux-edge"}, &stdout, &stderr); code != 0 {
			t.Fatalf("procd %s failed: code=%d stderr=%q", action, code, stderr.String())
		}
		if action == "status" && !strings.Contains(stdout.String(), "running") {
			t.Fatalf("procd status stdout = %q, want running", stdout.String())
		}
	}
	wantControlCmds := []recordedServiceCmd{
		{name: scriptPath, args: []string{"start"}},
		{name: scriptPath, args: []string{"stop"}},
		{name: scriptPath, args: []string{"restart"}},
		{name: scriptPath, args: []string{"status"}},
	}
	if !reflect.DeepEqual(cmds, wantControlCmds) {
		t.Fatalf("control commands = %#v, want %#v", cmds, wantControlCmds)
	}

	// Uninstall stops, disables, and removes script even if stop returns error.
	cmds = nil
	failStop = true
	stdout.Reset()
	stderr.Reset()
	if code := runClusterService(context.Background(), env, []string{"uninstall", "--name", "webmux-edge"}, &stdout, &stderr); code != 0 {
		t.Fatalf("procd uninstall failed: code=%d stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(scriptPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("init script still exists after uninstall: err=%v", err)
	}
	wantUninstallCmds := []recordedServiceCmd{
		{name: scriptPath, args: []string{"stop"}},
		{name: scriptPath, args: []string{"disable"}},
	}
	if !reflect.DeepEqual(cmds, wantUninstallCmds) {
		t.Fatalf("uninstall commands = %#v, want %#v", cmds, wantUninstallCmds)
	}
}

func TestClusterServiceCommandFailurePropagation(t *testing.T) {
	var cmds []recordedServiceCmd
	env, _ := newFakeSystemdEnv(t, "alice", func(_ context.Context, _, _ io.Writer, name string, args ...string) error {
		cmds = append(cmds, recordedServiceCmd{name: name, args: append([]string(nil), args...)})
		return errors.New("permission denied")
	})
	cfgPath := writeTestClusterConfig(t, validSingleUserNodeJSON)

	var stdout, stderr bytes.Buffer
	if code := runClusterService(context.Background(), env, []string{"install", "--config", cfgPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if len(cmds) != 1 || cmds[0].name != "systemctl" || !reflect.DeepEqual(cmds[0].args, []string{"daemon-reload"}) {
		t.Fatalf("expected only daemon-reload before aborting, got %#v", cmds)
	}

	cmds = nil
	stderr.Reset()
	if code := runClusterService(context.Background(), env, []string{"status"}, &stdout, &stderr); code != 1 {
		t.Fatalf("status code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "permission denied") {
		t.Fatalf("stderr = %q, want error message", stderr.String())
	}
}
