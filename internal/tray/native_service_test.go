package tray

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

type fakeStdinRunner struct {
	runFn   func(ctx context.Context, argv, env []string, stdin string) (Result, error)
	startFn func(argv, env []string) (Process, error)
}

func (f *fakeStdinRunner) Run(ctx context.Context, argv, env []string) (Result, error) {
	return f.runFn(ctx, argv, env, "")
}

func (f *fakeStdinRunner) RunWithStdin(ctx context.Context, argv, env []string, stdin io.Reader) (Result, error) {
	body := ""
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		body = string(b)
	}
	return f.runFn(ctx, argv, env, body)
}

func (f *fakeStdinRunner) Start(argv, env []string) (Process, error) {
	return f.startFn(argv, env)
}

type fakeProcess struct {
	pid  int
	code int
	done chan struct{}
}

func (p *fakeProcess) PID() int              { return p.pid }
func (p *fakeProcess) Done() <-chan struct{} { return p.done }
func (p *fakeProcess) ExitCode() int         { return p.code }

type conditionalDialer struct {
	addr  string
	ready func() bool
}

func (d *conditionalDialer) DialContext(ctx context.Context) (net.Conn, error) {
	if !d.ready() {
		return nil, localclient.ErrNotRunning
	}
	var nd net.Dialer
	return nd.DialContext(ctx, "tcp", d.addr)
}

func TestSettingsBackendAndWSLHost(t *testing.T) {
	s := DefaultSettings()
	if s.ResolveBackend(true) != BackendWindows {
		t.Fatalf("auto with native exe = %s, want windows", s.ResolveBackend(true))
	}
	if s.ResolveBackend(false) != BackendWSL {
		t.Fatalf("auto without native exe = %s, want wsl", s.ResolveBackend(false))
	}
	s.Backend = BackendWSL
	if s.ResolveBackend(true) != BackendWSL {
		t.Fatalf("explicit wsl = %s", s.ResolveBackend(true))
	}
	s.Backend = BackendWindows
	if s.ResolveBackend(false) != BackendWindows {
		t.Fatalf("explicit windows = %s", s.ResolveBackend(false))
	}

	path := filepath.Join(t.TempDir(), "tray.json")
	for name, content := range map[string]string{
		"bad backend":          `{"backend":"macos"}`,
		"bad wslHost":          `{"wslHost":"always"}`,
		"non-loopback host":    `{"wslHostListen":"192.168.1.5:7682"}`,
		"malformed hostport":   `{"wslHostListen":"127.0.0.1"}`,
		"relative native exe":  `{"nativeWebmux":"bin/webmux.exe"}`,
		"relative native conf": `{"nativeConfig":"config.toml"}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSettings(path); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}

	custom := DefaultSettings()
	custom.Backend = BackendWindows
	custom.WSLHost = WSLHostOn
	custom.WSLHostListen = "127.0.0.1:7689"
	if err := SaveSettings(path, custom); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(path)
	if err != nil || !reflect.DeepEqual(got, custom) {
		t.Fatalf("round-trip = %+v, err=%v", got, err)
	}
}

func TestNativeServiceSetHostUsesStdinNeverArgv(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "webmux.exe")
	if err := os.WriteFile(exe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotArgv []string
	var gotStdin string
	runner := &fakeStdinRunner{
		runFn: func(_ context.Context, argv, _ []string, stdin string) (Result, error) {
			gotArgv = slices.Clone(argv)
			gotStdin = stdin
			if slices.Contains(argv, "-h") {
				return Result{Stderr: []byte("  -log-file string\n")}, nil
			}
			if slices.Contains(argv, "version") {
				return Result{Stdout: []byte(`{"v":1,"version":"0.12.0","contract":1}`)}, nil
			}
			return Result{Stdout: []byte("changed\n")}, nil
		},
	}
	svc := &NativeService{
		Runner:     runner,
		Executable: exe,
		Config:     `C:\Users\u\AppData\Roaming\webmux\config.toml`,
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}
	build, err := svc.Check(context.Background())
	if err != nil || build.Version != "0.12.0" {
		t.Fatalf("Check = %+v, %v", build, err)
	}
	changed, err := svc.SetHost(context.Background(), HostEntry{
		ID:       "wsl",
		Name:     "WSL (Ubuntu)",
		URL:      "http://127.0.0.1:7682",
		Platform: "wsl",
		Token:    "super-secret-token",
	})
	if err != nil || !changed {
		t.Fatalf("SetHost = changed:%v err:%v", changed, err)
	}
	for _, arg := range gotArgv {
		if strings.Contains(arg, "super-secret-token") {
			t.Fatalf("secret token leaked into argv: %q", gotArgv)
		}
	}
	if gotStdin != "super-secret-token" {
		t.Fatalf("stdin token = %q, want super-secret-token", gotStdin)
	}
	if !slices.Contains(gotArgv, "--token-stdin") {
		t.Fatalf("expected --token-stdin in argv: %q", gotArgv)
	}
}

func TestWSLCompanionAutoStartsOnNonCollidingPortAndSyncsHost(t *testing.T) {
	wslStarted := false
	var wslStartArgv []string
	var syncedHost HostEntry
	configNotified := false

	// Fake WSL local API server once started.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case contract.PathStatus:
			_ = json.NewEncoder(w).Encode(contract.StatusV1{
				V:               contract.V,
				State:           contract.StateRunning,
				Launcher:        contract.LauncherWindowsTray,
				Sessions:        new(int),
				Listen:          "127.0.0.1:7682",
				TokenConfigured: true,
				URLs:            contract.URLs{Local: "http://127.0.0.1:7682"},
			})
		case contract.PathToken:
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "wsl-local-token"})
		case contract.PathShutdown:
			wslStarted = false
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wslRunner := &fakeStdinRunner{
		runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
			if slices.Contains(argv, "-h") {
				return Result{Stderr: []byte("  -log-file string\n")}, nil
			}
			if slices.Contains(argv, "version") {
				return Result{Stdout: []byte(`{"v":1,"version":"0.12.0","contract":1}`)}, nil
			}
			if slices.Contains(argv, "status") {
				if !wslStarted {
					return Result{Stdout: []byte(`{"v":1,"state":"stopped","listen":"127.0.0.1:7681"}`)}, nil
				}
				return Result{Stdout: []byte(`{"v":1,"state":"running","listen":"127.0.0.1:7682","tokenConfigured":true,"urls":{"local":"http://127.0.0.1:7682"}}`)}, nil
			}
			return Result{}, nil
		},
		startFn: func(argv, _ []string) (Process, error) {
			wslStartArgv = slices.Clone(argv)
			wslStarted = true
			return &fakeProcess{pid: 42, done: make(chan struct{})}, nil
		},
	}

	wslSvc := &WSLService{
		Runner:  wslRunner,
		Target:  Target{Distro: "Ubuntu", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Dial: func(Target) localclient.Dialer {
			return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: func() bool { return wslStarted }}
		},
	}

	nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
	_ = os.WriteFile(nativeExe, []byte("exe"), 0o600)
	nativeRunner := &fakeStdinRunner{
		runFn: func(_ context.Context, argv, _ []string, stdin string) (Result, error) {
			if slices.Contains(argv, "set") {
				syncedHost = HostEntry{Token: stdin}
				for i := 0; i+1 < len(argv); i++ {
					switch argv[i] {
					case "--id":
						syncedHost.ID = argv[i+1]
					case "--name":
						syncedHost.Name = argv[i+1]
					case "--url":
						syncedHost.URL = argv[i+1]
					case "--platform":
						syncedHost.Platform = argv[i+1]
					}
				}
				return Result{Stdout: []byte("changed\n")}, nil
			}
			return Result{Stdout: []byte("unchanged\n")}, nil
		},
	}
	nativeSvc := &NativeService{
		Runner:     nativeRunner,
		Executable: nativeExe,
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}

	comp := NewWSLCompanion(WSLCompanionOptions{
		WSL:           wslSvc,
		Primary:       nativeSvc,
		Mode:          WSLHostAuto,
		Distro:        "Ubuntu",
		AutoStart:     true,
		PrimaryListen: func() string { return "http://127.0.0.1:7681" },
		PollInterval:  10 * time.Millisecond,
		StartTimeout:  2 * time.Second,
		OnConfigChanged: func() {
			configNotified = true
		},
	})

	snap := comp.Sync(context.Background(), true)
	if snap.State != CompanionRunning || !snap.Synced || !snap.RestartPending {
		t.Fatalf("unexpected companion snapshot: %+v", snap)
	}
	if !slices.Contains(wslStartArgv, "127.0.0.1:7682") {
		t.Fatalf("expected non-colliding --listen 127.0.0.1:7682 in WSL start argv: %q", wslStartArgv)
	}
	if syncedHost.ID != "wsl" || syncedHost.Name != "WSL (Ubuntu)" || syncedHost.URL != "http://127.0.0.1:7682" || syncedHost.Platform != "wsl" || syncedHost.Token != "wsl-local-token" {
		t.Fatalf("unexpected synced host: %+v", syncedHost)
	}
	if !configNotified {
		t.Fatal("expected OnConfigChanged callback when host config changed")
	}
	comp.ClearRestartPending()
	if comp.Snapshot().RestartPending {
		t.Fatal("expected RestartPending to be cleared after ClearRestartPending")
	}
	if err := comp.Stop(context.Background(), false); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if comp.Snapshot().State != CompanionStopped {
		t.Fatalf("state after Stop = %s, want stopped", comp.Snapshot().State)
	}
	comp.Close()
	comp.Configure(WSLCompanionOptions{WSL: wslSvc, Primary: nativeSvc, Mode: WSLHostAuto})
	if comp.Sync(context.Background(), true).State != CompanionStopped {
		t.Fatalf("Sync after Close unexpectedly changed state: %+v", comp.Snapshot())
	}
}

func TestWSLCompanionTransientErrorPreservesHostAndEarlyExitFailsFast(t *testing.T) {
	// Invalid ports rejected by Settings.Validate.
	for _, badListen := range []string{"127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:abc"} {
		s := DefaultSettings()
		s.WSLHostListen = badListen
		if err := s.Validate(); err == nil {
			t.Fatalf("expected invalid wslHostListen %q to fail validation", badListen)
		}
	}

	// Long distro display names are bounded to 64 runes.
	longName := WSLHostDisplayName(strings.Repeat("a", 80))
	if len([]rune(longName)) > 64 {
		t.Fatalf("WSLHostDisplayName exceeded 64 runes: len=%d %q", len([]rune(longName)), longName)
	}

	// Transient WSL.Check error must NOT call Primary.RemoveHost.
	removed := false
	nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
	_ = os.WriteFile(nativeExe, []byte("exe"), 0o600)
	nativeSvc := &NativeService{
		Executable: nativeExe,
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "remove") {
					removed = true
				}
				return Result{Stdout: []byte("changed\n")}, nil
			},
		},
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}
	transientWSL := &WSLService{
		Target:  Target{Distro: "Ubuntu", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Runner: &fakeStdinRunner{
			runFn: func(context.Context, []string, []string, string) (Result, error) {
				return Result{}, context.DeadlineExceeded
			},
		},
		Dial: func(Target) localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}
	comp := NewWSLCompanion(WSLCompanionOptions{
		WSL:     transientWSL,
		Primary: nativeSvc,
		Mode:    WSLHostAuto,
		Distro:  "Ubuntu",
	})
	if snap := comp.Sync(context.Background(), false); snap.State != CompanionError {
		t.Fatalf("transient check state = %s, want error", snap.State)
	}
	if removed {
		t.Fatal("transient WSL.Check error must not remove [[hosts]] entry")
	}

	// Early exit of StartTrayWithListen fails fast instead of waiting StartTimeout.
	exited := make(chan struct{})
	close(exited)
	earlyWSL := &WSLService{
		Target:  Target{Distro: "Ubuntu", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "-h") {
					return Result{Stderr: []byte("  -log-file string\n")}, nil
				}
				if slices.Contains(argv, "version") {
					return Result{Stdout: []byte(`{"v":1,"version":"0.12.0","contract":1}`)}, nil
				}
				return Result{Stdout: []byte(`{"v":1,"state":"stopped","listen":"127.0.0.1:7681"}`)}, nil
			},
			startFn: func([]string, []string) (Process, error) {
				return &fakeProcess{pid: 99, code: 2, done: exited}, nil
			},
		},
		Dial: func(Target) localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}
	fastComp := NewWSLCompanion(WSLCompanionOptions{
		WSL:          earlyWSL,
		Primary:      nativeSvc,
		Mode:         WSLHostOn,
		Distro:       "Ubuntu",
		PollInterval: 5 * time.Second,
		StartTimeout: 30 * time.Second,
	})
	start := time.Now()
	snap := fastComp.Sync(context.Background(), true)
	if snap.State != CompanionError || time.Since(start) > 2*time.Second {
		t.Fatalf("early exit did not fail fast: snap=%+v elapsed=%v", snap, time.Since(start))
	}
}

func TestTargetServiceClassifyChange(t *testing.T) {
	builder := func(s Settings) ManagedService {
		if s.ResolveBackend(true) == BackendWindows {
			return &NativeService{Executable: "C:\\webmux.exe", Config: s.NativeConfig, LogFile: s.NativeLogFile}
		}
		return &WSLService{Target: TargetOf(s), LogFile: s.LogFile}
	}
	base := DefaultSettings()
	ts := NewManagedTargetService(builder, base)

	// auto -> windows while native is already active needs neither stop nor refresh.
	explicitWin := base
	explicitWin.Backend = BackendWindows
	if chg := ts.ClassifyChange(base, explicitWin); chg.NeedsStop() || chg.NeedsRefresh() || chg.BinaryChanged {
		t.Fatalf("auto->windows should be no-op on native: %+v", chg)
	}

	// Changing WSL distro while native is active must not stop or refresh primary.
	distroChange := base
	distroChange.Distro = "Debian"
	if chg := ts.ClassifyChange(base, distroChange); chg.NeedsStop() || chg.NeedsRefresh() || chg.BinaryChanged {
		t.Fatalf("distro change in native mode should not affect primary: %+v", chg)
	}

	// Changing nativeConfig while native is active requires stop & recheck.
	cfgChange := base
	cfgChange.NativeConfig = `C:\custom\config.toml`
	if chg := ts.ClassifyChange(base, cfgChange); !chg.NativePaths || !chg.NeedsStop() {
		t.Fatalf("nativeConfig change should trigger NativePaths+NeedsStop: %+v", chg)
	}

	// Switching native -> wsl triggers BackendChanged+NeedsStop.
	toWSL := base
	toWSL.Backend = BackendWSL
	if chg := ts.ClassifyChange(base, toWSL); !chg.BackendChanged || !chg.NeedsStop() {
		t.Fatalf("windows->wsl should trigger BackendChanged+NeedsStop: %+v", chg)
	}
}

func TestWSLCompanionPortCollisionWithActiveSessionsPreservesWSLAndRemovesHost(t *testing.T) {
	var shutdownCalled atomic.Bool
	setHostCalled := false
	removedHost := false

	sessions := 3
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case contract.PathStatus:
			_ = json.NewEncoder(w).Encode(contract.StatusV1{
				V:               contract.V,
				State:           contract.StateRunning,
				Record:          true,
				LocalAPI:        true,
				Launcher:        contract.LauncherWindowsTray,
				Listen:          "[::]:7681",
				Sessions:        &sessions,
				TokenConfigured: true,
				URLs:            contract.URLs{Local: "http://127.0.0.1:7681"},
			})
		case contract.PathShutdown:
			shutdownCalled.Store(true)
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wslSvc := &WSLService{
		Target:  Target{Distro: "Debian", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "-h") {
					return Result{Stderr: []byte("  -log-file string\n")}, nil
				}
				return Result{Stdout: []byte(`{"v":1,"version":"0.20.1-dev.27","contract":1}`)}, nil
			},
		},
		Dial: func(Target) localclient.Dialer {
			return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: func() bool { return true }}
		},
	}

	nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
	_ = os.WriteFile(nativeExe, []byte("exe"), 0o600)
	nativeSvc := &NativeService{
		Executable: nativeExe,
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "set") {
					setHostCalled = true
				}
				if slices.Contains(argv, "remove") {
					removedHost = true
					return Result{Stdout: []byte("changed\n")}, nil
				}
				return Result{Stdout: []byte("unchanged\n")}, nil
			},
		},
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}

	comp := NewWSLCompanion(WSLCompanionOptions{
		WSL:           wslSvc,
		Primary:       nativeSvc,
		Mode:          WSLHostAuto,
		Distro:        "Debian",
		AutoStart:     true,
		PrimaryListen: func() string { return "" }, // defaults to 7681
	})
	defer comp.Close()

	snap := comp.Sync(context.Background(), false)
	if snap.State != CompanionError {
		t.Fatalf("state = %s, want error (snap=%+v)", snap.State, snap)
	}
	if !strings.Contains(snap.Reason, "7681") || !strings.Contains(snap.Reason, "3 个会话") {
		t.Fatalf("unexpected collision reason: %q", snap.Reason)
	}
	if shutdownCalled.Load() {
		t.Fatal("must not shut down WSL instance with active sessions")
	}
	if setHostCalled {
		t.Fatal("must not write colliding port 7681 into primary [[hosts]]")
	}
	if !removedHost {
		t.Fatal("expected colliding [[hosts]] entry to be removed")
	}
}

func TestWSLCompanionMigratesIdleTrayManagedWSLOffPrimaryPort(t *testing.T) {
	var stateMu sync.Mutex
	wslState := "running-7681"
	getState := func() string {
		stateMu.Lock()
		defer stateMu.Unlock()
		return wslState
	}
	setState := func(next string) {
		stateMu.Lock()
		wslState = next
		stateMu.Unlock()
	}

	var startArgv []string
	var syncedHost HostEntry
	configNotified := false
	zero := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case contract.PathStatus:
			switch getState() {
			case "running-7681":
				_ = json.NewEncoder(w).Encode(contract.StatusV1{
					V:               contract.V,
					State:           contract.StateRunning,
					Record:          true,
					LocalAPI:        true,
					Launcher:        contract.LauncherWindowsTray,
					Listen:          "127.0.0.1:7681",
					Sessions:        &zero,
					TokenConfigured: true,
					URLs:            contract.URLs{Local: "http://127.0.0.1:7681"},
				})
			case "running-7682":
				_ = json.NewEncoder(w).Encode(contract.StatusV1{
					V:               contract.V,
					State:           contract.StateRunning,
					Record:          true,
					LocalAPI:        true,
					Launcher:        contract.LauncherWindowsTray,
					Listen:          "127.0.0.1:7682",
					Sessions:        &zero,
					TokenConfigured: true,
					URLs:            contract.URLs{Local: "http://127.0.0.1:7682"},
				})
			default:
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		case contract.PathToken:
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "wsl-migrated-token"})
		case contract.PathShutdown:
			setState("stopped")
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wslSvc := &WSLService{
		Target:  Target{Distro: "Debian", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "-h") {
					return Result{Stderr: []byte("  -log-file string\n")}, nil
				}
				if slices.Contains(argv, "version") {
					return Result{Stdout: []byte(`{"v":1,"version":"0.21.1","contract":1}`)}, nil
				}
				if slices.Contains(argv, "status") && getState() == "stopped" {
					return Result{Stdout: []byte(`{"v":1,"state":"stopped","listen":"127.0.0.1:7681"}`)}, nil
				}
				return Result{}, nil
			},
			startFn: func(argv, _ []string) (Process, error) {
				startArgv = slices.Clone(argv)
				setState("running-7682")
				return &fakeProcess{pid: 77, done: make(chan struct{})}, nil
			},
		},
		Dial: func(Target) localclient.Dialer {
			return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: func() bool { return getState() != "stopped" }}
		},
	}

	nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
	_ = os.WriteFile(nativeExe, []byte("exe"), 0o600)
	nativeSvc := &NativeService{
		Executable: nativeExe,
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, stdin string) (Result, error) {
				if slices.Contains(argv, "set") {
					syncedHost = HostEntry{Token: stdin}
					for i := 0; i+1 < len(argv); i++ {
						if argv[i] == "--url" {
							syncedHost.URL = argv[i+1]
						}
					}
					// Even when config.toml already has the same 7682 entry
					// ("unchanged"), migration must still notify OnConfigChanged
					// so a port-conflict-failed primary can start.
					return Result{Stdout: []byte("unchanged\n")}, nil
				}
				return Result{Stdout: []byte("unchanged\n")}, nil
			},
		},
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}

	comp := NewWSLCompanion(WSLCompanionOptions{
		WSL:             wslSvc,
		Primary:         nativeSvc,
		Mode:            WSLHostAuto,
		Distro:          "Debian",
		AutoStart:       true,
		PrimaryListen:   func() string { return "" },
		PollInterval:    10 * time.Millisecond,
		StartTimeout:    2 * time.Second,
		OnConfigChanged: func() { configNotified = true },
	})
	defer comp.Close()

	snap := comp.Sync(context.Background(), false)
	if snap.State != CompanionRunning || !snap.Synced || snap.LocalURL != "http://127.0.0.1:7682" || snap.RestartPending {
		t.Fatalf("unexpected migrated snapshot: %+v", snap)
	}
	if !slices.Contains(startArgv, "127.0.0.1:7682") {
		t.Fatalf("expected --listen 127.0.0.1:7682 in WSL restart argv: %q", startArgv)
	}
	if syncedHost.URL != "http://127.0.0.1:7682" || syncedHost.Token != "wsl-migrated-token" {
		t.Fatalf("unexpected synced host: %+v", syncedHost)
	}
	if !configNotified {
		t.Fatal("expected OnConfigChanged callback after migration even when host entry was unchanged")
	}
}

func TestWSLCompanionMirroredModeTreatsPrimaryLoopbackAsStopped(t *testing.T) {
	var started atomic.Bool
	var startArgv []string
	var syncedURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case contract.PathStatus:
			_ = json.NewEncoder(w).Encode(contract.StatusV1{
				V:               contract.V,
				State:           contract.StateRunning,
				Record:          true,
				LocalAPI:        true,
				Listen:          "127.0.0.1:7682",
				TokenConfigured: true,
				URLs:            contract.URLs{Local: "http://127.0.0.1:7682"},
			})
		case contract.PathToken:
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "wsl-mirrored-token"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wslSvc := &WSLService{
		Target:  Target{Distro: "Ubuntu", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "-h") {
					return Result{Stderr: []byte("  -log-file string\n")}, nil
				}
				if slices.Contains(argv, "version") {
					return Result{Stdout: []byte(`{"v":1,"version":"0.21.1","contract":1}`)}, nil
				}
				// Before WSL starts, mirrored loopback probes hit Windows native
				// on 127.0.0.1:7681 -> record=false, localApi=false, unauthorized.
				if slices.Contains(argv, "status") && !started.Load() {
					return Result{Stdout: []byte(`{"v":1,"state":"running","record":false,"localApi":false,"listen":"127.0.0.1:7681","health":{"status":"unauthorized"},"urls":{"local":"http://127.0.0.1:7681"}}`)}, nil
				}
				return Result{}, nil
			},
			startFn: func(argv, _ []string) (Process, error) {
				startArgv = slices.Clone(argv)
				started.Store(true)
				return &fakeProcess{pid: 88, done: make(chan struct{})}, nil
			},
		},
		Dial: func(Target) localclient.Dialer {
			return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: started.Load}
		},
	}

	nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
	_ = os.WriteFile(nativeExe, []byte("exe"), 0o600)
	nativeSvc := &NativeService{
		Executable: nativeExe,
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				for i := 0; i+1 < len(argv); i++ {
					if argv[i] == "--url" {
						syncedURL = argv[i+1]
					}
				}
				return Result{Stdout: []byte("changed\n")}, nil
			},
		},
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}

	comp := NewWSLCompanion(WSLCompanionOptions{
		WSL:            wslSvc,
		Primary:        nativeSvc,
		Mode:           WSLHostAuto,
		Distro:         "Ubuntu",
		AutoStart:      true,
		PrimaryListen:  func() string { return "http://127.0.0.1:7681" },
		PrimaryRunning: func() bool { return true },
		PollInterval:   10 * time.Millisecond,
		StartTimeout:   2 * time.Second,
	})
	defer comp.Close()

	snap := comp.Sync(context.Background(), false)
	if snap.State != CompanionRunning || !snap.Synced || syncedURL != "http://127.0.0.1:7682" {
		t.Fatalf("mirrored mode false collision: snap=%+v syncedURL=%q startArgv=%q", snap, syncedURL, startArgv)
	}
}

func TestWSLCompanionCollidingListenOverrideSkipsMigration(t *testing.T) {
	var shutdownCalled atomic.Bool
	zero := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case contract.PathStatus:
			_ = json.NewEncoder(w).Encode(contract.StatusV1{
				V:               contract.V,
				State:           contract.StateRunning,
				Record:          true,
				LocalAPI:        true,
				Launcher:        contract.LauncherWindowsTray,
				Listen:          "127.0.0.1:7681",
				Sessions:        &zero,
				TokenConfigured: true,
				URLs:            contract.URLs{Local: "http://127.0.0.1:7681"},
			})
		case contract.PathShutdown:
			shutdownCalled.Store(true)
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wslSvc := &WSLService{
		Target:  Target{Distro: "Debian", Webmux: "~/.local/bin/webmux"},
		LogFile: "~/.local/state/webmux/webmux.log",
		Runner: &fakeStdinRunner{
			runFn: func(_ context.Context, argv, _ []string, _ string) (Result, error) {
				if slices.Contains(argv, "-h") {
					return Result{Stderr: []byte("  -log-file string\n")}, nil
				}
				return Result{Stdout: []byte(`{"v":1,"version":"0.21.1","contract":1}`)}, nil
			},
		},
		Dial: func(Target) localclient.Dialer {
			return &conditionalDialer{addr: srv.Listener.Addr().String(), ready: func() bool { return true }}
		},
	}

	nativeExe := filepath.Join(t.TempDir(), "webmux.exe")
	_ = os.WriteFile(nativeExe, []byte("exe"), 0o600)
	nativeSvc := &NativeService{
		Executable: nativeExe,
		Runner: &fakeStdinRunner{
			runFn: func(context.Context, []string, []string, string) (Result, error) {
				return Result{Stdout: []byte("unchanged\n")}, nil
			},
		},
		Dial: func() localclient.Dialer {
			return localclient.UnixDialer{Path: filepath.Join(t.TempDir(), "missing.sock")}
		},
	}

	comp := NewWSLCompanion(WSLCompanionOptions{
		WSL:            wslSvc,
		Primary:        nativeSvc,
		Mode:           WSLHostAuto,
		Distro:         "Debian",
		AutoStart:      true,
		PrimaryListen:  func() string { return "http://127.0.0.1:7681" },
		ListenOverride: "127.0.0.1:7681",
	})
	defer comp.Close()

	if snap := comp.Sync(context.Background(), false); snap.State != CompanionError {
		t.Fatalf("expected CompanionError for colliding ListenOverride, got %+v", snap)
	}
	if shutdownCalled.Load() {
		t.Fatal("must not shut down WSL when ListenOverride collides with primary port")
	}
}
