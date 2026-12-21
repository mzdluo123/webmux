package tray

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

type companionUpgradeRunner struct {
	installRunner
	before string
}

func (r *companionUpgradeRunner) Run(ctx context.Context, argv, env []string) (Result, error) {
	if argv[len(argv)-1] == "-h" {
		switch r.before {
		case "missing":
			return Result{Code: 1, Stderr: []byte("no such file")}, nil
		case "legacy":
			return Result{}, nil
		}
		return Result{Stdout: []byte("-log-file")}, nil
	}
	if argv[len(argv)-1] == "--json" && len(r.program("install")) == 0 {
		return Result{Stdout: []byte("webmux " + r.before)}, nil
	}
	return r.installRunner.Run(ctx, argv, env)
}

func TestWSLCompanionAutoUpgrade(t *testing.T) {
	const target = "0.23.1-dev.14"
	for _, tc := range []struct {
		name, before string
		wantInstall  bool
	}{
		{"older", "0.20.1-dev.27", true},
		{"legacy", "legacy", true},
		{"matched", target, false},
		{"newer", "0.23.1-dev.15", false},
		{"unknown", "dev", false},
		{"missing", "missing", false},
		{"disabled", "0.20.1-dev.27", false},
		{"no-digests", "0.20.1-dev.27", false},
		{"failed", "0.20.1-dev.27", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &companionUpgradeRunner{
				installRunner: installRunner{machine: "x86_64", installed: target},
				before:        tc.before,
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "webmux-"+target+"-linux-amd64"), serverBinary, 0600); err != nil {
				t.Fatal(err)
			}
			svc := &WSLService{
				Runner: runner, Target: Target{Distro: "Debian", Webmux: "~/.local/bin/webmux"},
				Version: target, DownloadDir: dir, Digests: map[string]string{"amd64": sum(serverBinary)},
			}
			if tc.name == "no-digests" {
				svc.Digests = nil
			}
			runner.noMount = tc.name == "failed"
			var message string
			opts := normalizeCompanionOptions(WSLCompanionOptions{
				WSL: svc, AutoUpgrade: tc.name != "disabled",
				Notify: func(_, msg string) { message = msg },
			})
			err := opts.checkInstalled(t.Context())
			if tc.before == "missing" {
				if !errors.Is(err, ErrWebmuxMissing) {
					t.Fatalf("missing probe: %v", err)
				}
			} else if err != nil {
				t.Fatalf("usable host blocked: %v", err)
			}
			if (len(runner.program("install")) == 1) != tc.wantInstall ||
				(message != "") != (tc.wantInstall || runner.noMount) {
				t.Fatalf("calls=%v, message=%q", runner.calls, message)
			}
		})
	}
}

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
