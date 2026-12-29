//go:build linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestServeMultiWorkerSmokeOverUnixSocket(t *testing.T) {
	testWorkerOperations(t, false)
}

func TestSingleWorkerOperationsOverFleetStream(t *testing.T) {
	testWorkerOperations(t, true)
}

func testWorkerOperations(t *testing.T, single bool) {
	binary := strings.TrimSpace(os.Getenv("WEBMUX_TEST_BINARY"))
	if binary == "" {
		t.Skip("WEBMUX_TEST_BINARY is not set")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatalf("resolve WEBMUX_TEST_BINARY: %v", err)
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("WEBMUX_TEST_BINARY must name an executable file: %q (%v)", binary, err)
	}

	previousExecutable := serverExecutable
	serverExecutable = func() string { return binary }
	t.Cleanup(func() { serverExecutable = previousExecutable })

	var listener net.Listener
	var dial func(context.Context, string, string) (net.Conn, error)
	if single {
		provider := &singleWorkerProvider{cfg: singleNodeConfig{ID: "router", Grant: "admin"}, conns: make(chan net.Conn), done: make(chan struct{})}
		listener = provider
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			serve, e := provider.prepare(r.Context(), multiregistry.DataSpec{Worker: "router", Principal: "admin", Operation: multiregistry.WorkspaceOperation, SourceIP: netip.MustParseAddr("192.0.2.4")})
			if e != nil {
				t.Error(e)
				return
			}
			ws, e := websocket.Accept(w, r, nil)
			if e != nil {
				t.Error(e)
				return
			}
			defer func() { _ = ws.CloseNow() }()
			_ = serve(r.Context(), ws)
		}))
		t.Cleanup(server.Close)
		dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			ws, _, e := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if e != nil {
				return nil, e
			}
			return websocket.NetConn(t.Context(), ws, websocket.MessageBinary), nil
		}
	} else {
		socketPath := filepath.Join(t.TempDir(), "worker.sock")
		listener, err = net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		}
	}
	t.Cleanup(func() { _ = listener.Close() })

	publicURL, err := url.Parse("https://webmux.example")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	stateDir := t.TempDir()
	go func() {
		serveDone <- serveWorker(ctx, listener, publicURL, stateDir, nil, 0, nil)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-serveDone:
			if err != nil {
				t.Errorf("serveMultiWorker returned: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("serveMultiWorker did not stop after cancellation")
		}
	})

	transport := &http.Transport{
		DialContext:       dial,
		DisableKeepAlives: true,
	}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	const origin = "https://webmux.example"
	const prefix = "/terminals/node-a"

	request := func(method, path, requestOrigin string, body io.Reader) (*http.Response, error) {
		t.Helper()
		req, err := http.NewRequest(method, "http://webmux.example"+path, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Origin", requestOrigin)
		req.Header.Set(webbase.WorkerHeader, prefix)
		return client.Do(req)
	}
	readResponse := func(resp *http.Response) []byte {
		t.Helper()
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read HTTP response: %v", err)
		}
		return data
	}

	var health struct {
		OK bool `json:"ok"`
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := request(http.MethodGet, "/api/health", origin, nil)
		if err == nil {
			body := readResponse(resp)
			if resp.StatusCode == http.StatusOK {
				if err := json.Unmarshal(body, &health); err != nil {
					t.Fatalf("decode health response %q: %v", body, err)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("GET /api/health returned %d: %s", resp.StatusCode, body)
			}
		} else if time.Now().After(deadline) {
			t.Fatalf("GET /api/health over Unix socket: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !health.OK {
		t.Fatal("worker health check failed")
	}

	wrongHost, err := http.NewRequest(http.MethodGet, "http://webmux.example/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	wrongHost.Host = "another.example"
	wrongHost.Header.Set("Origin", origin)
	wrongHost.Header.Set(webbase.WorkerHeader, prefix)
	resp, err := client.Do(wrongHost)
	if err != nil {
		t.Fatal(err)
	}
	if body := readResponse(resp); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong Host status = %d, want %d: %s", resp.StatusCode, http.StatusForbidden, body)
	}

	resp, err = request(http.MethodGet, "/api/health", "https://another.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if body := readResponse(resp); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong Origin status = %d, want %d: %s", resp.StatusCode, http.StatusForbidden, body)
	}

	resp, err = request(http.MethodGet, "/", origin, nil)
	if err != nil {
		t.Fatal(err)
	}
	page := readResponse(resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d: %s", resp.StatusCode, http.StatusOK, page)
	}
	if !strings.Contains(string(page), fmt.Sprintf(`name="webmux-base-path" content="%s"`, prefix)) {
		t.Fatalf("served page did not contain worker base path %q", prefix)
	}

	workspace := t.TempDir()
	if err := os.Mkdir(filepath.Join(workspace, "shared-dir"), 0700); err != nil {
		t.Fatal(err)
	}
	resp, err = request(http.MethodGet, "/api/fs/dirs?prefix="+url.QueryEscape(workspace+"/shared"), origin, nil)
	if err != nil {
		t.Fatal(err)
	}
	if body := readResponse(resp); resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "shared-dir") {
		t.Fatalf("directory listing: %d: %s", resp.StatusCode, body)
	}

	createBody, err := json.Marshal(contract.CreateSessionRequest{
		ClientRequestID: "multi-worker-smoke-session",
		Cwd:             workspace,
		Cmd:             []string{"/bin/sh", "-c", "exec sleep 60"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err = request(http.MethodPost, "/api/sessions", origin, strings.NewReader(string(createBody)))
	if err != nil {
		t.Fatalf("POST /api/sessions: %v", err)
	}
	createResponse := readResponse(resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/sessions status = %d, want %d: %s", resp.StatusCode, http.StatusCreated, createResponse)
	}
	var created contract.CreateSessionResult
	if err := json.Unmarshal(createResponse, &created); err != nil {
		t.Fatalf("decode created session response %q: %v", createResponse, err)
	}
	if created.Session.ID == "" || len(created.Session.Cmd) == 0 || created.Session.Cmd[0] != "/bin/sh" {
		t.Fatalf("invalid created session response: %+v", created.Session)
	}

	// Reopen the session list through separate upgraded connections.
	for range 2 {
		readCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		ws, _, dialErr := websocket.Dial(readCtx, "ws://webmux.example/ws/sessions", &websocket.DialOptions{
			HTTPClient: &http.Client{Transport: transport}, Subprotocols: []string{"webmux"},
			HTTPHeader: http.Header{"Origin": []string{origin}, webbase.WorkerHeader: []string{prefix}},
		})
		if dialErr != nil {
			stop()
			t.Fatal(dialErr)
		}
		_, snapshot, readErr := ws.Read(readCtx)
		_ = ws.CloseNow()
		stop()
		if readErr != nil || !strings.Contains(string(snapshot), created.Session.ID) {
			t.Fatalf("workspace snapshot: %v: %s", readErr, snapshot)
		}
	}
	resp, err = request(http.MethodDelete, "/api/sessions/"+created.Session.ID, origin, nil)
	if err != nil {
		t.Fatalf("DELETE /api/sessions/%s: %v", created.Session.ID, err)
	}
	if body := readResponse(resp); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/sessions/%s status = %d, want %d: %s", created.Session.ID, resp.StatusCode, http.StatusNoContent, body)
	}
}
