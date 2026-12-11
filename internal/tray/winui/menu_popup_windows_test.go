//go:build windows

package winui

import (
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/tray"
)

func TestWindowsIconDecodeAndHostPopupLifecycle(t *testing.T) {
	for name, ico := range map[string][]byte{
		"stopped":  iconStopped,
		"starting": iconStarting,
		"running":  iconRunning,
		"error":    iconError,
	} {
		h := createIconFromICO(ico, 16)
		if h == 0 {
			t.Fatalf("createIconFromICO(%s) returned 0", name)
		}
		_, _, _ = procDestroyIcon.Call(uintptr(h))
	}

	done := make(chan error, 1)
	var host *trayHost
	ready := make(chan struct{})
	host = newTrayHost(trayHostCallbacks{
		OnReady: func() {
			host.SetIcon(iconRunning)
			host.SetTooltip("WebMux · 运行中")

			ctrl := newMenuController(host.HWND(), FluentPaletteFor(true, 0x0078d4, true), func(MenuActionID, string) {}, t.Logf)
			snap := tray.Snapshot{
				State:     tray.StateRunning,
				HasStatus: true,
				Sessions:  1,
				Status: contract.StatusV1{
					State:           contract.StateRunning,
					TokenConfigured: true,
					URLs:            contract.URLs{Local: "http://127.0.0.1:7681"},
				},
			}
			model := buildMenuModel(snap, view{settings: tray.DefaultSettings(), native: true, nativeAvail: true})
			ctrl.Open(Rect{Left: 200, Top: 200, Right: 224, Bottom: 224}, model, FluentPaletteFor(true, 0x0078d4, true))
			if !ctrl.IsOpen() {
				t.Errorf("expected Fluent popup menu to be open")
			}
			ctrl.UpdateTheme(FluentPaletteFor(false, 0x0067c0, true))
			ctrl.UpdateModel(model)
			ctrl.Destroy()

			close(ready)
			host.Quit()
		},
		Logf: t.Logf,
	})

	go func() {
		done <- host.Run()
	}()

	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		host.Quit()
		t.Fatal("timed out waiting for tray host OnReady")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("trayHost.Run returned error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for tray host Quit")
	}
}
