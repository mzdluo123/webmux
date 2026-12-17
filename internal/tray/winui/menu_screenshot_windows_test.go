//go:build windows

package winui

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/tray"
	"github.com/rainchan/webmux/internal/update"
	"github.com/rainchan/webmux/internal/wslclient"
)

// TestWindowsRenderFluentMenuScreenshots renders the real Win32 GDI+ /
// ClearType Fluent popup menu into PNG files when WEBMUX_TRAY_SCREENSHOT_DIR
// is set, and always verifies the rendering pipeline produces non-empty output.
func TestWindowsRenderFluentMenuScreenshots(t *testing.T) {
	in := gdiplusStartupInput{GdiplusVersion: 1}
	var token uintptr
	if st, _, _ := procGdiplusStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0); st == 0 && token != 0 {
		defer func() { _, _, _ = procGdiplusShutdown.Call(token) }()
	}

	const dpi uint32 = 144 // 150% HiDPI Windows 11 scaling

	nativeModel := sampleNativeRunningModel()
	wslModel := sampleWSLFirewallModel()

	lightPalette := FluentPaletteFor(false, 0x0067c0, true)
	darkPalette := FluentPaletteFor(true, 0x60cdff, true)

	// 1. Light mode root menu (Windows native running, hovering "打开 WebMux").
	lightRoot := renderPopupToImage(t, &nativeModel.Header, nativeModel.Items, rootMenuWidthDP, dpi, lightPalette, HitResult{Row: 3, Button: -1}, -1)

	// 2. Dark mode root menu (hovering "重启" in service bar).
	darkRoot := renderPopupToImage(t, &nativeModel.Header, nativeModel.Items, rootMenuWidthDP, dpi, darkPalette, HitResult{Row: 0, Button: 2}, -1)

	// 3. Dark mode with "运行环境" cascading submenu open beside root.
	envIdx := findItemIndex(nativeModel.Items, "environment")
	darkRootWithSub := renderPopupToImage(t, &nativeModel.Header, nativeModel.Items, rootMenuWidthDP, dpi, darkPalette, HitResult{Row: envIdx, Button: -1}, envIdx)
	darkSubEnv := renderPopupToImage(t, nil, nativeModel.Items[envIdx].Children, 0, dpi, darkPalette, HitResult{Row: 1, Button: -1}, -1)

	// 4. Light mode WSL with firewall warning + "复制链接" submenu open beside root.
	copyIdx := findItemIndex(wslModel.Items, "copy-links")
	lightWSLRoot := renderPopupToImage(t, &wslModel.Header, wslModel.Items, rootMenuWidthDP, dpi, lightPalette, HitResult{Row: copyIdx, Button: -1}, copyIdx)
	lightCopySub := renderPopupToImage(t, nil, wslModel.Items[copyIdx].Children, 0, dpi, lightPalette, HitResult{Row: 0, Button: -1}, -1)

	outDir := os.Getenv("WEBMUX_TRAY_SCREENSHOT_DIR")
	if outDir == "" {
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir screenshot dir: %v", err)
	}

	writePNG(t, filepath.Join(outDir, "tray-menu-light.png"), frameSinglePopup(lightRoot, dpi, false))
	writePNG(t, filepath.Join(outDir, "tray-menu-dark.png"), frameSinglePopup(darkRoot, dpi, true))

	envLayout := LayoutPopup(&nativeModel.Header, nativeModel.Items, rootMenuWidthDP, dpi, 0)
	envOffsetY := int(envLayout.RowRects[envIdx].Top - envLayout.Padding)
	writePNG(t, filepath.Join(outDir, "tray-menu-dark-submenu.png"), frameCascadePopups(darkRootWithSub, darkSubEnv, envOffsetY, dpi, true))

	wslLayout := LayoutPopup(&wslModel.Header, wslModel.Items, rootMenuWidthDP, dpi, 0)
	copyOffsetY := int(wslLayout.RowRects[copyIdx].Top - wslLayout.Padding)
	writePNG(t, filepath.Join(outDir, "tray-menu-light-wsl-submenu.png"), frameCascadePopups(lightWSLRoot, lightCopySub, copyOffsetY, dpi, false))
}

func findItemIndex(items []MenuItem, id string) int {
	for i, it := range items {
		if it.ID == id {
			return i
		}
	}
	return 0
}

func sampleNativeRunningModel() MenuModel {
	tunnelEnabled := true
	snap := tray.Snapshot{
		State:     tray.StateRunning,
		HasStatus: true,
		Sessions:  3,
		Mode:      tray.ModeTray,
		Status: contract.StatusV1{
			State:           contract.StateRunning,
			Version:         "0.22.0",
			Listen:          "0.0.0.0:7681",
			TokenConfigured: true,
			LogFile:         `C:\Users\dev\AppData\Local\WebMux\webmux-native.log`,
			Config:          contract.ConfigRef{Exists: true, Path: `C:\Users\dev\.config\webmux\config.toml`},
			URLs: contract.URLs{
				Local: "http://127.0.0.1:7681",
				Remote: []contract.RemoteURL{
					{URL: "http://192.168.1.24:7681", Interface: "Wi-Fi", Kind: "lan"},
					{URL: "http://100.88.12.5:7681", Interface: "Tailscale", Kind: "tailscale"},
				},
				Access: []contract.AccessLink{
					{Provider: "cloudflare", Label: "Cloudflare Tunnel", URL: "https://webmux.example.com", Public: true},
				},
			},
			Tunnel: &contract.TunnelStatus{
				Enabled:           &tunnelEnabled,
				State:             contract.TunnelReady,
				PublicURL:         "https://webmux.example.com",
				SettingsAvailable: true,
			},
		},
	}
	v := view{
		settings:         tray.DefaultSettings(),
		native:           true,
		nativeAvail:      true,
		distros:          []wslclient.Distro{{Name: "Ubuntu-24.04", Default: true}, {Name: "Debian"}},
		autostart:        true,
		installSupported: true,
		companion:        tray.WSLCompanionSnapshot{State: tray.CompanionRunning, Distro: "Ubuntu-24.04"},
		selfUpdate:       tray.SelfUpdateView{Release: true, Installed: true, Latest: "0.22.1", Status: "有新版本 0.22.1 可用", Channel: update.ChannelStable},
	}
	return buildMenuModel(snap, v)
}

func sampleWSLFirewallModel() MenuModel {
	snap := tray.Snapshot{
		State:     tray.StateRunning,
		HasStatus: true,
		Sessions:  2,
		Mode:      tray.ModeSystemd,
		Status: contract.StatusV1{
			State:           contract.StateRunning,
			Version:         "0.22.0",
			Listen:          "0.0.0.0:7681",
			TokenConfigured: true,
			LogFile:         "/home/dev/.local/state/webmux/webmux.log",
			Config:          contract.ConfigRef{Exists: true, Path: "/home/dev/.config/webmux/config.toml"},
			URLs: contract.URLs{
				Local: "http://127.0.0.1:7681",
				Remote: []contract.RemoteURL{
					{URL: "http://192.168.1.24:7681", Interface: "Wi-Fi", Kind: "lan"},
				},
			},
		},
	}
	v := view{
		settings:         tray.Settings{Backend: tray.BackendWSL, Mode: tray.ModeAuto, AutoUpdate: true, UpdateChannel: update.ChannelStable},
		native:           false,
		nativeAvail:      true,
		distros:          []wslclient.Distro{{Name: "Ubuntu-24.04", Default: true}, {Name: "Arch"}},
		detected:         true,
		detection:        tray.Detection{Systemd: true, Unit: true},
		plan:             tray.ForwardPlan{Needed: true, Candidates: []tray.Candidate{{Address: "192.168.1.24", Interface: "Wi-Fi", Category: tray.NetworkPrivate}}},
		firewall:         tray.FirewallCheck{Checked: true, RulePresent: false},
		forwarding:       []string{"192.168.1.24:7681"},
		autostart:        true,
		installSupported: true,
		selfUpdate:       tray.SelfUpdateView{Release: true, Installed: true, Channel: update.ChannelStable},
	}
	return buildMenuModel(snap, v)
}

func renderPopupToImage(t *testing.T, header *MenuHeader, items []MenuItem, widthDP int, dpi uint32, palette FluentPalette, hover HitResult, openSub int) *image.NRGBA {
	t.Helper()
	layout := LayoutPopup(header, items, widthDP, dpi, 0)
	w, h := int(layout.Width), int(layout.ViewportHeight)
	if w <= 0 || h <= 0 {
		t.Fatalf("invalid popup dimensions %dx%d", w, h)
	}

	memDC, _, _ := procCreateCompatibleDC.Call(0)
	if memDC == 0 {
		t.Fatal("CreateCompatibleDC failed")
	}
	defer func() { _, _, _ = procDeleteDC.Call(memDC) }()

	bmi := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:       layout.Width,
			Height:      -layout.ViewportHeight,
			Planes:      1,
			BitCount:    32,
			Compression: biRGB,
		},
	}
	var bits uintptr
	dib, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bmi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		t.Fatal("CreateDIBSection failed")
	}
	defer func() { _, _, _ = procDeleteObject.Call(dib) }()

	oldBmp, _, _ := procSelectObject.Call(memDC, dib)
	defer func() { _, _, _ = procSelectObject.Call(memDC, oldBmp) }()

	fonts := newFontSet(dpi)
	defer fonts.Destroy()

	paintPopup(memDC, paintContext{
		palette: palette,
		fonts:   &fonts,
		layout:  layout,
		header:  header,
		items:   items,
		hover:   hover,
		pressed: hitNone,
		openSub: openSub,
	})

	raw := make([]byte, w*h*4)
	lines, _, _ := procGetDIBits.Call(memDC, dib, 0, uintptr(h), uintptr(unsafe.Pointer(&raw[0])), uintptr(unsafe.Pointer(&bmi)), dibRGBColors)
	if int(lines) != h {
		t.Fatalf("GetDIBits returned %d lines, want %d", lines, h)
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	nonZero := 0
	for y := range h {
		for x := range w {
			off := (y*w + x) * 4
			b, g, r := raw[off], raw[off+1], raw[off+2]
			if r != 0 || g != 0 || b != 0 {
				nonZero++
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	if nonZero == 0 {
		t.Fatal("rendered popup image is completely black")
	}
	return img
}

func frameSinglePopup(popup *image.NRGBA, dpi uint32, dark bool) *image.NRGBA {
	pad := int(scaleDP(28, dpi))
	w := popup.Bounds().Dx() + pad*2
	h := popup.Bounds().Dy() + pad*2
	canvas := newDesktopBackdrop(w, h, dark)
	compositeRoundedWindow(canvas, popup, pad, pad, float64(scaleDP(8, dpi)), dark)
	return canvas
}

func frameCascadePopups(root, sub *image.NRGBA, subOffsetY int, dpi uint32, dark bool) *image.NRGBA {
	pad := int(scaleDP(28, dpi))
	overlap := int(scaleDP(menuSubmenuOverlap, dpi))
	subX := pad + root.Bounds().Dx() - overlap
	subY := pad + subOffsetY
	if subY < pad {
		subY = pad
	}
	w := subX + sub.Bounds().Dx() + pad
	h := max(pad+root.Bounds().Dy(), subY+sub.Bounds().Dy()) + pad
	canvas := newDesktopBackdrop(w, h, dark)
	compositeRoundedWindow(canvas, root, pad, pad, float64(scaleDP(8, dpi)), dark)
	compositeRoundedWindow(canvas, sub, subX, subY, float64(scaleDP(8, dpi)), dark)
	return canvas
}

// newDesktopBackdrop paints a soft Windows 11-like gradient background so the
// popup's rounded corners, border and drop shadow are clearly legible.
func newDesktopBackdrop(w, h int, dark bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		fy := float64(y) / float64(max(h-1, 1))
		for x := range w {
			fx := float64(x) / float64(max(w-1, 1))
			t := 0.55*fx + 0.45*fy
			var r, g, b uint8
			if dark {
				r = uint8(16 + t*14)
				g = uint8(24 + t*20)
				b = uint8(38 + t*28)
			} else {
				r = uint8(224 + t*16)
				g = uint8(234 + t*12)
				b = uint8(246 + t*6)
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return img
}

// compositeRoundedWindow draws a soft DWM-like drop shadow and clips src to a
// smooth rounded rectangle of radius r pixels onto dst at (ox, oy).
func compositeRoundedWindow(dst, src *image.NRGBA, ox, oy int, r float64, dark bool) {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	shadowRadius := 18
	shadowOffsetY := 6
	maxShadowAlpha := 0.22
	if dark {
		maxShadowAlpha = 0.48
	}

	// Soft distance-field shadow.
	y0 := max(0, oy-shadowRadius+shadowOffsetY)
	y1 := min(dst.Bounds().Dy(), oy+sh+shadowRadius+shadowOffsetY)
	x0 := max(0, ox-shadowRadius)
	x1 := min(dst.Bounds().Dx(), ox+sw+shadowRadius)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			d := roundedRectSDF(float64(x-ox), float64(y-(oy+shadowOffsetY)), float64(sw), float64(sh), r)
			if d <= 0 || d >= float64(shadowRadius) {
				continue
			}
			falloff := 1.0 - d/float64(shadowRadius)
			alpha := falloff * falloff * maxShadowAlpha
			blendPixel(dst, x, y, color.NRGBA{R: 0, G: 0, B: 0, A: uint8(alpha * 255)})
		}
	}

	// Anti-aliased rounded window blit.
	for y := range sh {
		dy := oy + y
		if dy < 0 || dy >= dst.Bounds().Dy() {
			continue
		}
		for x := range sw {
			dx := ox + x
			if dx < 0 || dx >= dst.Bounds().Dx() {
				continue
			}
			d := roundedRectSDF(float64(x)+0.5, float64(y)+0.5, float64(sw), float64(sh), r)
			if d >= 0.75 {
				continue
			}
			cov := 1.0
			if d > -0.75 {
				cov = (0.75 - d) / 1.5
			}
			c := src.NRGBAAt(x, y)
			c.A = uint8(math.Round(cov * 255))
			blendPixel(dst, dx, dy, c)
		}
	}
}

func roundedRectSDF(px, py, w, h, r float64) float64 {
	cx := px - w/2
	cy := py - h/2
	qx := math.Abs(cx) - (w/2 - r)
	qy := math.Abs(cy) - (h/2 - r)
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	in := math.Min(math.Max(qx, qy), 0)
	return out + in - r
}

func blendPixel(dst *image.NRGBA, x, y int, src color.NRGBA) {
	if src.A == 0 {
		return
	}
	if src.A == 255 {
		dst.SetNRGBA(x, y, src)
		return
	}
	bg := dst.NRGBAAt(x, y)
	a := float64(src.A) / 255.0
	inv := 1.0 - a
	dst.SetNRGBA(x, y, color.NRGBA{
		R: uint8(math.Round(float64(src.R)*a + float64(bg.R)*inv)),
		G: uint8(math.Round(float64(src.G)*a + float64(bg.G)*inv)),
		B: uint8(math.Round(float64(src.B)*a + float64(bg.B)*inv)),
		A: 255,
	})
}

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}
