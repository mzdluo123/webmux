//go:build linux

package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/rainchan/webmux/internal/config"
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
	defer func() { _ = ln.Close() }()
	wrapped := &workerPeerListener{UnixListener: ln, gatewayUID: uint32(os.Getuid())}
	client, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	conn, err := wrapped.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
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

func TestMultiWorkerAdvertisesOnlyAuditedTerminalSurface(t *testing.T) {
	cfg := config.Config{Features: config.FeatureConfig{Enabled: []string{"launch"}}}
	capabilities := multiWorkerCapabilities(&featureServices{}, cfg)
	for _, feature := range capabilities.Features {
		if feature.Enabled {
			t.Fatalf("unrouted feature was advertised: %s", feature.ID)
		}
	}
	available := 0
	for _, capability := range capabilities.Capabilities {
		if capability.Available {
			if capability.ID != "terminal.pty" {
				t.Fatalf("unrouted capability was advertised: %s", capability.ID)
			}
			available++
		}
	}
	if available != 1 || !cfg.Features.Has("launch") {
		t.Fatal("terminal capability or read-only launch catalog was lost")
	}
}

func TestWorkerHomeRequiresUsableNSSDirectory(t *testing.T) {
	d := t.TempDir()
	if err := checkWorkerHome(d); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, "plain")
	if err := os.WriteFile(f, []byte("not a home"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", "relative", "/", "/root", "/root/child", f, filepath.Join(d, "missing")} {
		if err := checkWorkerHome(invalid); err == nil {
			t.Fatalf("unexpected usable home %q", invalid)
		}
	}
	if os.Geteuid() != 0 {
		bad := filepath.Join(d, "not_searchable")
		if err := os.Mkdir(bad, 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(bad, 0700) })
		if err := checkWorkerHome(bad); err == nil {
			t.Fatal("accepted non-searchable home")
		}
	}
}

func TestWorkerReadyPrivateDescriptor(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	defer func() { _ = w.Close() }()
	if _, err := openWorkerReady(int(r.Fd())); err == nil {
		t.Fatal("read end accepted")
	}
	if err := checkWorkerFDNumbers(3, 3); err == nil {
		t.Fatal("listener alias accepted")
	}
	if err := checkWorkerFDNumbers(3, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := openWorkerReady(-1); err == nil {
		t.Fatal("missing descriptor accepted")
	}
	for _, code := range []byte{'H', 'R', 'Y'} {
		t.Run(string(code), func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			fd, err := syscall.Dup(int(w.Fd()))
			_ = w.Close()
			if err != nil {
				t.Fatal(err)
			}
			ready, err := openWorkerReady(fd)
			if err != nil {
				_ = syscall.Close(fd)
				t.Fatal(err)
			}
			if code == 'Y' {
				ln := &workerReadyListener{Listener: workerReadyTestListener{accept: func() (net.Conn, error) {
					got, err := io.ReadAll(r)
					if err != nil || string(got) != "Y" {
						t.Fatalf("at first Accept: got %q, err %v", got, err)
					}
					return nil, net.ErrClosed
				}}, ready: ready}
				if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
					t.Fatalf("underlying listener not called: %v", err)
				}
			} else {
				if err := ready.report(code); err != nil {
					t.Fatal(err)
				}
				if err := ready.report('Y'); err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(r)
				if err != nil || string(got) != string(code) {
					t.Fatalf("readiness report = %q, %v", got, err)
				}
			}
		})
	}
}

type workerReadyTestListener struct {
	net.Listener
	accept func() (net.Conn, error)
}

func (ln workerReadyTestListener) Accept() (net.Conn, error) { return ln.accept() }
