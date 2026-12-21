//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/runtime"
)

func TestWindowsControlMCPServers(t *testing.T) {
	dir := t.TempDir()
	socket, err := runtime.SocketPath(dir, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := runtime.ListenSocket(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	owned := func() string { return socket }
	got := controlMCPServers(exe, owned)(t.Context())
	if len(got) != 1 || got[0].Command != exe || got[0].Name != "webmux" {
		t.Fatalf("control MCP servers = %+v", got)
	}
	if path, ok := mcpSocket(dir, exe); !ok || path != socket {
		t.Fatalf("history socket = %q, ok = %t", path, ok)
	}
	text := filepath.Join(dir, "webmux.txt")
	if err := os.WriteFile(text, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{text, dir, filepath.Join(dir, "missing.exe")} {
		if mcpAvailable(socket, invalid) {
			t.Fatalf("invalid MCP program accepted: %q", invalid)
		}
	}
	if mcpAvailable(text, exe) {
		t.Fatal("regular file accepted as MCP socket")
	}
}
