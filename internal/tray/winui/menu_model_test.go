package winui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/update"
	"github.com/rainchan/webmux/internal/wslclient"
)

func findItem(items []MenuItem, id string) (MenuItem, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
		if len(it.Children) > 0 {
			if found, ok := findItem(it.Children, id); ok {
				return found, true
			}
		}
	}
	return MenuItem{}, false
}

func TestBuildMenuModelRunningNativeAndDynamicLinks(t *testing.T) {
	remotes := make([]contract.RemoteURL, 0, 12)
	for i := range 12 {
		remotes = append(remotes, contract.RemoteURL{
			URL:       fmt.Sprintf("http://192.168.1.%d:7681", 10+i),
			Interface: fmt.Sprintf("eth%d", i),
			Kind:      "lan",
		})
	}
	distros := make([]wslclient.Distro, 0, 20)
	for i := range 20 {
		distros = append(distros, wslclient.Distro{
			Name:    fmt.Sprintf("Distro-%02d", i),
			Default: i == 0,
		})
	}
	tunnelEnabled := true
	snap := tray.Snapshot{
		State:     tray.StateRunning,
		HasStatus: true,
		Sessions:  3,
		Mode:      tray.ModeTray,
		Status: contract.StatusV1{
			State:           contract.StateRunning,
			Listen:          "0.0.0.0:7681",
			TokenConfigured: true,
			LogFile:         `C:\Users\u\AppData\Local\WebMux\webmux-native.log`,
			Config:          contract.ConfigRef{Exists: true, Path: `C:\Users\u\.config\webmux\config.toml`},
			URLs: contract.URLs{
				Local:  "http://127.0.0.1:7681",
				Remote: remotes,
				Access: []contract.AccessLink{
					{Provider: "cloudflare", Label: "Cloudflare", URL: "https://demo.trycloudflare.com", Public: true},
				},
			},
			Tunnel: &contract.TunnelStatus{
				Enabled:           &tunnelEnabled,
				State:             contract.TunnelReady,
				PublicURL:         "https://demo.trycloudflare.com",
				SettingsAvailable: true,
			},
		},
	}
	v := view{
		settings:         tray.DefaultSettings(),
		native:           true,
		nativeAvail:      true,
		distros:          distros,
		autostart:        true,
		installSupported: true,
		companion:        tray.WSLCompanionSnapshot{State: tray.CompanionRunning, Distro: "Distro-00"},
		selfUpdate:       tray.SelfUpdateView{Release: true, Installed: true, Channel: update.ChannelStable},
	}

	model := buildMenuModel(snap, v)

	if model.Header.Kind != StatusRunning {
		t.Fatalf("Header.Kind = %v, want StatusRunning", model.Header.Kind)
	}
	if !strings.Contains(model.Header.Subtitle, "Windows 原生") {
		t.Fatalf("Header.Subtitle = %q, want Windows 原生", model.Header.Subtitle)
	}

	// Service bar: running managed instance disables Start, enables Stop and Restart.
	bar, ok := findItem(model.Items, "service-bar")
	if !ok || bar.Kind != ItemServiceBar || len(bar.Buttons) != 3 {
		t.Fatalf("service-bar = %+v, ok=%v", bar, ok)
	}
	if bar.Buttons[0].Enabled || !bar.Buttons[1].Enabled || !bar.Buttons[2].Enabled {
		t.Fatalf("service bar enabled = [%v %v %v], want [false true true]",
			bar.Buttons[0].Enabled, bar.Buttons[1].Enabled, bar.Buttons[2].Enabled)
	}

	// Dynamic copy links are no longer capped by legacy systray pool sizes (8).
	copyLinks, ok := findItem(model.Items, "copy-links")
	if !ok {
		t.Fatal("missing copy-links submenu")
	}
	linkActions := 0
	for _, c := range copyLinks.Children {
		if c.Action == ActionCopyLink {
			linkActions++
		}
	}
	// 1 local + 12 remote + 1 access = 14 copyable links.
	if linkActions != 14 {
		t.Fatalf("copyable link count = %d, want 14", linkActions)
	}

	// Dynamic distros are no longer capped by legacy systray pool size (16).
	distroSub, ok := findItem(model.Items, "distro")
	if !ok {
		t.Fatal("missing distro submenu")
	}
	// 1 default + 20 distros = 21 radio entries.
	if len(distroSub.Children) != 21 {
		t.Fatalf("distro children = %d, want 21", len(distroSub.Children))
	}

	// Token, public access, LAN toggle, WSL companion and autostart all present.
	for _, id := range []string{"open-local", "copy-token", "public-access", "tunnel-toggle", "lan-access", "wsl-host-auto", "autostart", "quit"} {
		if _, ok := findItem(model.Items, id); !ok {
			t.Errorf("expected menu item %q", id)
		}
	}
	lan, _ := findItem(model.Items, "lan-access")
	if lan.Kind != ItemToggle || !lan.Checked || !lan.Enabled {
		t.Fatalf("lan-access = %+v, want enabled checked toggle", lan)
	}
	// Native mode omits WSL launch mode section.
	if _, ok := findItem(model.Items, "mode-auto"); ok {
		t.Error("mode-auto should be omitted in Windows native mode")
	}
}

func TestBuildMenuModelWSLStoppedWithFirewallAndUpdate(t *testing.T) {
	snap := tray.Snapshot{
		State:     tray.StateStopped,
		HasStatus: true,
		Mode:      tray.ModeTray,
		Reason:    "服务已停止",
		Status: contract.StatusV1{
			State:  contract.StateStopped,
			Listen: "0.0.0.0:7681",
			Config: contract.ConfigRef{Exists: false},
		},
	}
	v := view{
		settings:     tray.Settings{Backend: tray.BackendWSL, Mode: tray.ModeAuto, AutoUpdate: true, UpdateChannel: update.ChannelDev},
		settingsWarn: invalidSetting,
		native:       false,
		nativeAvail:  false,
		distros:      []wslclient.Distro{{Name: "Ubuntu", Default: true}},
		detected:     true,
		detection:    tray.Detection{Systemd: false},
		plan: tray.ForwardPlan{
			Needed:     true,
			Candidates: []tray.Candidate{{Address: "192.168.1.5", Interface: "Wi-Fi", Category: tray.NetworkPrivate}},
		},
		firewall:   tray.FirewallCheck{Checked: true, RulePresent: false},
		selfUpdate: tray.SelfUpdateView{Release: true, Installed: true, Latest: "0.11.0", Status: "有新版本 0.11.0", Channel: update.ChannelDev},
	}

	model := buildMenuModel(snap, v)

	if model.Header.Kind != StatusStopped {
		t.Fatalf("Header.Kind = %v, want StatusStopped", model.Header.Kind)
	}
	if len(model.Header.Notices) != 3 {
		t.Fatalf("Notices count = %d (%+v), want 3 (reason + settingsWarn + updateStatus)", len(model.Header.Notices), model.Header.Notices)
	}

	bar, _ := findItem(model.Items, "service-bar")
	if !bar.Buttons[0].Enabled || bar.Buttons[1].Enabled || bar.Buttons[2].Enabled {
		t.Fatalf("stopped service bar enabled = [%v %v %v], want [true false false]",
			bar.Buttons[0].Enabled, bar.Buttons[1].Enabled, bar.Buttons[2].Enabled)
	}

	if open, _ := findItem(model.Items, "open-local"); open.Enabled {
		t.Error("open-local should be disabled when stopped")
	}
	if _, ok := findItem(model.Items, "copy-links"); ok {
		t.Error("copy-links should be hidden when stopped with no links")
	}
	if _, ok := findItem(model.Items, "init-config"); !ok {
		t.Error("expected init-config when config does not exist")
	}
	if fw, ok := findItem(model.Items, "lan-firewall-action"); !ok || !fw.Enabled {
		t.Fatalf("expected enabled lan-firewall-action, got %+v ok=%v", fw, ok)
	}
	if upd, ok := findItem(model.Items, "update-tray"); !ok || !upd.Enabled || !strings.Contains(upd.Title, "0.11.0") {
		t.Fatalf("expected enabled update-tray for 0.11.0, got %+v ok=%v", upd, ok)
	}
	if modeSys, ok := findItem(model.Items, "mode-systemd"); !ok || modeSys.Enabled {
		t.Fatalf("expected disabled mode-systemd when systemd unavailable, got %+v ok=%v", modeSys, ok)
	}
	if winBackend, ok := findItem(model.Items, "backend-windows"); !ok || winBackend.Enabled {
		t.Fatalf("expected disabled backend-windows when native unavailable, got %+v ok=%v", winBackend, ok)
	}
	if devCh, ok := findItem(model.Items, "channel-dev"); !ok || !devCh.Checked {
		t.Fatalf("expected checked channel-dev, got %+v ok=%v", devCh, ok)
	}
}

func TestFluentPaletteContrastAndAccentAdaptation(t *testing.T) {
	darkDefault := FluentPaletteFor(true, 0, false)
	lightDefault := FluentPaletteFor(false, 0, false)
	if !darkDefault.Dark || lightDefault.Dark {
		t.Fatal("dark flag mismatch")
	}
	if relativeLuminance(darkDefault.Surface) >= relativeLuminance(lightDefault.Surface) {
		t.Fatal("dark surface should be darker than light surface")
	}

	// Very dark user accent in dark mode should be lifted for legibility.
	darkAccent := FluentPaletteFor(true, 0x050520, true)
	if relativeLuminance(darkAccent.Accent) <= relativeLuminance(0x050520) {
		t.Fatalf("dark mode accent %#06x was not lightened", darkAccent.Accent)
	}
	// Very bright user accent in light mode should be darkened for legibility.
	lightAccent := FluentPaletteFor(false, 0xe8f5ff, true)
	if relativeLuminance(lightAccent.Accent) >= relativeLuminance(0xe8f5ff) {
		t.Fatalf("light mode accent %#06x was not darkened", lightAccent.Accent)
	}

	if got := rgbToCOLORREF(0x112233); got != 0x332211 {
		t.Fatalf("rgbToCOLORREF = %#06x, want 0x332211", got)
	}
	if got := rgbToARGB(0x112233, 0x80); got != 0x80112233 {
		t.Fatalf("rgbToARGB = %#08x, want 0x80112233", got)
	}
}

func TestEmbeddedIconsParseCleanly(t *testing.T) {
	icons := map[string][]byte{
		"stopped":  iconStopped,
		"starting": iconStarting,
		"running":  iconRunning,
		"error":    iconError,
	}
	for name, data := range icons {
		for _, want := range []int{16, 24, 32, 48} {
			img, ok := selectIconResource(data, want)
			if !ok || len(img) == 0 {
				t.Fatalf("selectIconResource(%s, %d) failed", name, want)
			}
		}
	}
	if _, ok := selectIconResource([]byte("not an ico"), 16); ok {
		t.Fatal("invalid ico data should fail")
	}
}
