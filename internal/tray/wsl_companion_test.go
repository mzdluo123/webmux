package tray

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

func TestWSLCompanionSwitchDistro(t *testing.T) {
	for _, tc := range []struct {
		name     string
		launcher string
		sessions *int
		wantStop bool
	}{
		{"active", contract.LauncherWindowsTray, new(2), false},
		{"unknown", contract.LauncherWindowsTray, nil, false},
		{"external", contract.LauncherSystemd, new(0), false},
		{"idle", contract.LauncherWindowsTray, new(0), true},
		{"unreachable", "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stopped := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case contract.PathStatus:
					if tc.launcher == "" {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					_ = json.NewEncoder(w).Encode(contract.StatusV1{
						V: contract.V, State: contract.StateRunning, Launcher: tc.launcher, Sessions: tc.sessions,
					})
				case contract.PathShutdown:
					var req contract.ShutdownRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.KillSessions || req.Force {
						t.Errorf("shutdown request %+v, err %v", req, err)
					}
					stopped = true
					_ = json.NewEncoder(w).Encode(contract.ShutdownResponse{OK: true})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			old := &WSLService{Target: Target{Distro: "Ubuntu"}, Dial: func(Target) localclient.Dialer {
				return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: func() bool { return true }}
			}}
			comp := NewWSLCompanion(WSLCompanionOptions{WSL: old})
			defer comp.Close()
			comp.startedHere = true
			next := &WSLService{Target: Target{Distro: "Debian"}}
			comp.Configure(WSLCompanionOptions{WSL: next, Distro: "Debian"})
			srv.Close()
			if stopped != tc.wantStop || comp.startedHere || comp.Snapshot().Distro != "Debian" {
				t.Fatalf("old stopped=%v, next owned=%v, snapshot=%+v", stopped, comp.startedHere, comp.Snapshot())
			}
		})
	}
}

func TestWSLCompanionOffRetiresOnlyIdleTrayLaunchedWSL(t *testing.T) {
	for _, tc := range []struct {
		name       string
		launcher   string
		sessions   *int
		record     bool
		wantStop   bool
		wantReason string
	}{
		{"idle", contract.LauncherWindowsTray, new(0), true, true, ""},
		{"active", contract.LauncherWindowsTray, new(2), true, false, "仍在运行（2 个会话）"},
		{"unknown sessions", contract.LauncherWindowsTray, nil, true, false, "仍在运行，未聚合"},
		{"external", contract.LauncherSystemd, new(0), true, false, ""},
		// Mirrored localhost answers with the native server itself.
		{"native via mirrored loopback", contract.LauncherWindowsTray, new(0), false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stopped := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case contract.PathStatus:
					_ = json.NewEncoder(w).Encode(contract.StatusV1{
						V: contract.V, State: contract.StateRunning, Launcher: tc.launcher,
						Sessions: tc.sessions, Record: tc.record,
					})
				case contract.PathShutdown:
					var req contract.ShutdownRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.KillSessions || req.Force {
						t.Errorf("shutdown request %+v, err %v", req, err)
					}
					stopped = true
					_ = json.NewEncoder(w).Encode(contract.ShutdownResponse{OK: true})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			wslSvc := &WSLService{Target: Target{Distro: "Ubuntu"}, Dial: func(Target) localclient.Dialer {
				return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: func() bool { return true }}
			}}
			nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
			if err := os.WriteFile(nativeExe, []byte("exe"), 0o600); err != nil {
				t.Fatal(err)
			}
			removed := false
			native := &NativeService{Executable: nativeExe, Runner: &fakeStdinRunner{
				runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
					removed = removed || slices.Contains(argv, "remove")
					return Result{Stdout: []byte("unchanged\n")}, nil
				},
			}}
			comp := NewWSLCompanion(WSLCompanionOptions{
				WSL: wslSvc, Primary: native, Mode: Settings{WSLHost: WSLHostOn}.EffectiveWSLHost(), Distro: "Ubuntu",
			})
			defer comp.Close()
			snap := comp.Sync(t.Context(), true)
			if stopped != tc.wantStop || !removed || snap.State != CompanionDisabled ||
				!strings.Contains(snap.Reason, tc.wantReason) || (tc.wantReason == "") != (snap.Reason == "") {
				t.Fatalf("stopped=%v removed=%v snapshot=%+v", stopped, removed, snap)
			}
		})
	}
}

func TestWSLCompanionInstallReportsSyncFailure(t *testing.T) {
	runner := &installRunner{machine: "x86_64", installed: "0.2.0"}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "webmux-0.2.0-linux-amd64"), serverBinary, 0600); err != nil {
		t.Fatal(err)
	}
	svc := &WSLService{
		Runner: runner, Target: Target{Distro: "Ubuntu", Webmux: "~/.local/bin/webmux"},
		Version: "0.2.0", DownloadDir: dir, Digests: map[string]string{"amd64": sum(serverBinary)},
	}
	comp := NewWSLCompanion(WSLCompanionOptions{WSL: svc, Primary: &NativeService{
		Runner: runner, Executable: "webmux.exe",
	}})
	defer comp.Close()
	// The installer reports the correct version, but the subsequent probe fails.
	err := comp.Install(t.Context())
	if !errors.Is(err, ErrCompanionSync) || len(runner.program("install")) != 1 || comp.Snapshot().Synced {
		t.Fatalf("install err=%v, snapshot=%+v", err, comp.Snapshot())
	}
}
