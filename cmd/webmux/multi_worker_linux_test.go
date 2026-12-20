//go:build linux

package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkerRouteBoundary(t *testing.T) {
	mux := workerHandler("webmux.example", "https://webmux.example",
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		route, host, origin string
		status              int
	}{
		{"/api/sessions", "webmux.example", "https://webmux.example", 204},
		{"/ws/s/real", "webmux.example", "https://webmux.example", 204},
		{"/api/sessions", "another.example", "https://webmux.example", 403},
		{"/api/sessions", "webmux.example", "https://another.example", 403},
		{"/api/%61uth/setup", "webmux.example", "", 404},
		{"/api/auth%2fstatus", "webmux.example", "", 404},
		{"/api/sessions/../auth/status", "webmux.example", "", 404},
		{"/local/v1/stop", "webmux.example", "", 404},
		{"/ws/hosts", "webmux.example", "", 404},
		{"/forward/project", "webmux.example", "", 404},
		{"/api/relay/auth/session", "webmux.example", "", 404},
	} {
		t.Run(tc.route+tc.host+tc.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.route, nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d; want %d", rec.Code, tc.status)
			}
		})
	}
}

func TestWorkerPrivateStateDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := checkWorkerStateDir(dir, uint32(os.Getuid())); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	if checkWorkerStateDir(alias, uint32(os.Getuid())) == nil {
		t.Fatal("accepted a symlink")
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if checkWorkerStateDir(dir, uint32(os.Getuid())) == nil {
		t.Fatal("accepted readable directory")
	}
}

func TestWorkerAcceptChecksPeerUID(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("run as unprivileged Linux account")
	}
	socket := filepath.Join(t.TempDir(), "worker.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	wrapped := &workerPeerListener{UnixListener: ln, gatewayUID: uint32(os.Getuid())}
	client, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	conn, err := wrapped.Accept()
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestWorkerPasswdIdentity(t *testing.T) {
	good := "alice@lab:x:2000:2100:Alice:/home/alice:/bin/zsh\n"
	if shell, err := parseWorkerPasswd(good, "alice@lab", "/home/alice", 2000, 2100); err != nil || shell != "/bin/zsh" {
		t.Fatalf("expected NSS shell, got %q, %v", shell, err)
	}
	for _, bad := range []string{
		"alice:x:2000:2100:Alice:/home/alice:/bin/zsh\n",
		"alice@lab:x:2000:2101:Alice:/home/alice:/bin/zsh\n",
		"alice@lab:x:2000:2100:Alice:/home/other:/bin/zsh\n",
		"alice@lab:x:2000:2100:Alice:/home/alice:/usr/sbin/nologin\n",
		"alice@lab:x:2000:2100:Alice:/home/alice:zsh\n",
		good + good,
	} {
		if _, err := parseWorkerPasswd(bad, "alice@lab", "/home/alice", 2000, 2100); err == nil {
			t.Fatalf("accepted ambiguous or non-login passwd record")
		}
	}
}
