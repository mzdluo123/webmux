//go:build linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestServeMultiWorkerSmokeOverUnixSocket(t *testing.T) {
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

	socketPath := filepath.Join(t.TempDir(), "worker.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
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
		serveDone <- serveMultiWorker(ctx, listener, publicURL, stateDir, nil, 0, nil)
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
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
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

	createBody, err := json.Marshal(contract.CreateSessionRequest{
		ClientRequestID: "multi-worker-smoke-session",
		Cwd:             t.TempDir(),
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

	resp, err = request(http.MethodDelete, "/api/sessions/"+created.Session.ID, origin, nil)
	if err != nil {
		t.Fatalf("DELETE /api/sessions/%s: %v", created.Session.ID, err)
	}
	if body := readResponse(resp); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/sessions/%s status = %d, want %d: %s", created.Session.ID, resp.StatusCode, http.StatusNoContent, body)
	}
}
