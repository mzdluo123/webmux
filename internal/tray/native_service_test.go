package tray

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type fakeRunner struct {
	runFn   func(ctx context.Context, argv []string) (Result, error)
	startFn func(argv []string) (Process, error)
}

func (f *fakeRunner) Run(ctx context.Context, argv, _ []string) (Result, error) {
	return f.runFn(ctx, argv)
}

func (f *fakeRunner) Start(argv, _ []string) (Process, error) {
	return f.startFn(argv)
}

type fakeProcess struct{ done chan struct{} }

func (p *fakeProcess) PID() int              { return 1 }
func (p *fakeProcess) Done() <-chan struct{} { return p.done }
func (p *fakeProcess) ExitCode() int         { return 0 }

func TestSettingsBackend(t *testing.T) {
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
		"unknown field":        `{"backend":"wsl","wslHosts":"on"}`,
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
	if err := SaveSettings(path, custom); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(path)
	if err != nil || !reflect.DeepEqual(got, custom) {
		t.Fatalf("round-trip = %+v, err=%v", got, err)
	}

	// Files from trays with the removed WSL companion still load, keeping
	// every other setting; the next save drops the companion keys.
	legacy := "\xef\xbb\xbf" + `{"backend":"windows","wslHost":"always","wslHostListen":"bad","distro":"Debian",` +
		`"mode":"tray","webmux":"~/.local/bin/webmux","config":"","logFile":"~/w.log","startWebMux":true,"forward":[]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = LoadSettings(path)
	if err != nil || got.Backend != BackendWindows || got.Distro != "Debian" || got.Mode != ModeTray || got.LogFile != "~/w.log" {
		t.Fatalf("legacy load = %+v, err=%v", got, err)
	}
	if err := SaveSettings(path, got); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "wslHost") {
		t.Fatalf("saved settings keep legacy keys: %s", data)
	}
}

func TestNativeServiceStartRemovesLegacyWSLHost(t *testing.T) {
	for _, tc := range []struct {
		name string
		res  Result
		err  error
	}{
		{"removed", Result{Stdout: []byte("changed\n")}, nil},
		{"absent", Result{Stdout: []byte("unchanged\n")}, nil},
		{"remove fails", Result{Code: 1, Stderr: []byte("bad config")}, nil},
		{"runner fails", Result{}, errors.New("spawn failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var removeArgv []string
			started := false
			svc := &NativeService{
				Executable: `C:\webmux.exe`,
				Config:     `C:\cfg.toml`,
				Runner: &fakeRunner{
					runFn: func(_ context.Context, argv []string) (Result, error) {
						removeArgv = argv
						return tc.res, tc.err
					},
					startFn: func(argv []string) (Process, error) {
						started = removeArgv != nil && slices.Contains(argv, "serve")
						return &fakeProcess{done: make(chan struct{})}, nil
					},
				},
			}
			if _, err := svc.StartTray(t.Context()); err != nil {
				t.Fatal(err)
			}
			want := []string{`C:\webmux.exe`, "config", "host", "remove", "--id", "wsl", "--config", `C:\cfg.toml`}
			if !slices.Equal(removeArgv, want) || !started {
				t.Fatalf("remove argv %q, started after removal %v", removeArgv, started)
			}
		})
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
