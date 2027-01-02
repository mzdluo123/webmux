//go:build windows

package main

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
)

func TestParseWinClusterNode(t *testing.T) {
	t.Run("single-user top-level bearer", func(t *testing.T) {
		raw := `{
			"version": 1,
			"mode": "single-user",
			"node_id": "win-dev-1",
			"controller_origin": "https://cluster.example.com",
			"base_path": "/mux",
			"credential_file": "C:\\ProgramData\\webmux\\node.credential",
			"state_dir": "C:\\ProgramData\\webmux\\state"
		}`
		cfg, err := parseWinClusterNode([]byte(raw))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Grant != "workspace" || cfg.effectiveWorkerOrigin() != "https://cluster.example.com" {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
	})

	t.Run("multi-user multi-controller failover with mTLS", func(t *testing.T) {
		raw := `{
			"version": 1,
			"mode": "multi-user",
			"node_id": "win-farm-1",
			"worker_origin": "https://fleet.example.com",
			"worker_dir": "C:\\ProgramData\\webmux\\workers",
			"controller_strategy": "failover",
			"controllers": [
				{
					"controller_origin": "https://ctrl-a.example.com",
					"base_path": "",
					"tls_cert": "C:\\ProgramData\\webmux\\node.crt",
					"tls_key": "C:\\ProgramData\\webmux\\node.key",
					"ca_file": "C:\\ProgramData\\webmux\\ca.crt",
					"dial_address": "10.0.0.10:8443"
				},
				{
					"controller_origin": "https://ctrl-b.example.com",
					"base_path": "/b",
					"credential_file": "C:\\ProgramData\\webmux\\b.cred"
				}
			]
		}`
		cfg, err := parseWinClusterNode([]byte(raw))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(cfg.Controllers) != 2 || cfg.effectiveWorkerOrigin() != "https://fleet.example.com" {
			t.Fatalf("unexpected cfg: %+v", cfg)
		}
	})

	invalid := []struct {
		name string
		raw  string
	}{
		{
			name: "combine top-level and controllers",
			raw:  `{"version":1,"mode":"single-user","node_id":"n1","controller_origin":"https://a.example.com","controllers":[{"controller_origin":"https://b.example.com","credential_file":"C:\\ProgramData\\webmux\\c"}]}`,
		},
		{
			name: "missing tls_key",
			raw:  `{"version":1,"mode":"single-user","node_id":"n1","controller_origin":"https://a.example.com","tls_cert":"C:\\ProgramData\\webmux\\c.pem"}`,
		},
		{
			name: "worker_dir in single-user",
			raw:  `{"version":1,"mode":"single-user","node_id":"n1","controller_origin":"https://a.example.com","worker_dir":"C:\\ProgramData\\webmux\\w"}`,
		},
		{
			name: "state_dir in multi-user",
			raw:  `{"version":1,"mode":"multi-user","node_id":"n1","controller_origin":"https://a.example.com","state_dir":"C:\\ProgramData\\webmux\\s"}`,
		},
		{
			name: "relative path rejected",
			raw:  `{"version":1,"mode":"multi-user","node_id":"n1","controller_origin":"https://a.example.com","worker_dir":"workers"}`,
		},
		{
			name: "invalid strategy",
			raw:  `{"version":1,"mode":"single-user","node_id":"n1","controller_origin":"https://a.example.com","controller_strategy":"roundrobin"}`,
		},
		{
			name: "linux multi-user fields rejected on windows",
			raw:  `{"version":1,"mode":"multi-user","node_id":"n1","controller_origin":"https://a.example.com","launcher_socket":"C:\\ProgramData\\webmux\\l.sock"}`,
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseWinClusterNode([]byte(tc.raw)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestWinClusterNodeDispatchCLI(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code, handled := multiServiceDispatch([]string{"multi-gateway"}, &stdout, &stderr); handled || code != 0 {
		t.Fatalf("linux-only command multi-gateway should not be handled on Windows: code=%d handled=%v", code, handled)
	}
	if code, handled := multiServiceDispatch([]string{"fleet-node", "--help"}, &stdout, &stderr); !handled || code != 0 {
		t.Fatalf("fleet-node --help: code=%d handled=%v", code, handled)
	}
	if !strings.Contains(stderr.String(), "--name WebMuxNode") || !strings.Contains(stderr.String(), "fleet-node service") {
		t.Fatalf("expected --name and service usage in help output, got: %q", stderr.String())
	}

	if got := buildWinClusterNodeServiceArgs(winnode.DefaultServiceName, `C:\ProgramData\webmux\node.json`); !reflect.DeepEqual(got, []string{"fleet-node", "--config", `C:\ProgramData\webmux\node.json`}) {
		t.Fatalf("default service args = %v", got)
	}
	if got := buildWinClusterNodeServiceArgs("CustomMuxNode", `C:\ProgramData\webmux\node.json`); !reflect.DeepEqual(got, []string{"fleet-node", "--config", `C:\ProgramData\webmux\node.json`, "--name", "CustomMuxNode"}) {
		t.Fatalf("custom service args = %v", got)
	}
	if got := resolveWinNodeServiceName("", "CfgNodeSvc"); got != "CfgNodeSvc" {
		t.Fatalf("resolveWinNodeServiceName cfg fallback = %q, want CfgNodeSvc", got)
	}
	if got := resolveWinNodeServiceName("CliNodeSvc", "CfgNodeSvc"); got != "CliNodeSvc" {
		t.Fatalf("resolveWinNodeServiceName cli override = %q, want CliNodeSvc", got)
	}
	if got := resolveWinControllerServiceName("", "CfgCtrlSvc"); got != "CfgCtrlSvc" {
		t.Fatalf("resolveWinControllerServiceName cfg fallback = %q, want CfgCtrlSvc", got)
	}

	stdout.Reset()
	stderr.Reset()
	if code, handled := multiServiceDispatch([]string{"fleet-node", "service", "--help"}, &stdout, &stderr); !handled || code != 0 {
		t.Fatalf("fleet-node service --help: code=%d handled=%v", code, handled)
	}
	if !strings.Contains(stdout.String(), "install --config") {
		t.Fatalf("expected install usage in service help output, got: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code, handled := multiServiceDispatch([]string{"fleet-node", "service", "install"}, &stdout, &stderr); !handled || code != 2 {
		t.Fatalf("install without --config: got code=%d handled=%v, want 2/true", code, handled)
	}
}

func TestWinProvidersRejectInvalidSpec(t *testing.T) {
	single := &winSingleWorkerProvider{
		cfg:   winClusterNodeConfig{ID: "win-1", Grant: "workspace"},
		conns: make(chan net.Conn),
		done:  make(chan struct{}),
	}
	if _, err := single.prepare(context.Background(), multiregistry.DataSpec{
		Operation: multiregistry.WorkspaceOperation,
		Worker:    "wrong-node",
		Principal: "workspace",
		SourceIP:  netip.MustParseAddr("198.51.100.1"),
	}); err != multiregistry.ErrAttachment {
		t.Fatalf("expected ErrAttachment for wrong node, got %v", err)
	}

	multi := &winMultiWorkerProvider{
		cfg: winClusterNodeConfig{ID: "win-2", Grant: "workspace"},
	}
	if _, err := multi.prepare(context.Background(), multiregistry.DataSpec{
		Operation: multiregistry.WorkspaceOperation,
		Worker:    "win-2",
		Principal: "workspace",
		SourceIP:  netip.MustParseAddr("198.51.100.1"),
	}); err != multiregistry.ErrAttachment {
		t.Fatalf("expected ErrAttachment without identity/manager, got %v", err)
	}
}
