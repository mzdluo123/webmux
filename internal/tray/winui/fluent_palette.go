package winui

import "math"

// FluentPalette holds RGB colors (0x00RRGGBB) following Windows 11 Fluent
// design tokens for Light and Dark themes.
type FluentPalette struct {
	Dark             bool
	Surface          uint32
	HeaderBg         uint32
	Border           uint32
	HoverBg          uint32
	PressedBg        uint32
	ButtonBg         uint32
	ButtonHoverBg    uint32
	ButtonBorder     uint32
	TextPrimary      uint32
	TextSecondary    uint32
	TextDisabled     uint32
	Divider          uint32
	Accent           uint32
	AccentText       uint32
	AccentSoftBg     uint32
	StatusRunning    uint32
	StatusStarting   uint32
	StatusStopped    uint32
	StatusError      uint32
	NoticeWarnBg     uint32
	NoticeWarnText   uint32
	NoticeWarnBorder uint32
	NoticeErrorBg    uint32
	NoticeErrorText  uint32
	NoticeErrorBdr   uint32
	NoticeInfoBg     uint32
	NoticeInfoText   uint32
	NoticeInfoBorder uint32
	DangerHoverBg    uint32
	DangerText       uint32
	ToggleOffTrack   uint32
	ToggleOffKnob    uint32
	ScrollThumb      uint32
}

// FluentPaletteFor returns the Windows 11 Fluent palette for dark/light mode,
// adapting the optional user accent color for safe contrast on the active surface.
func FluentPaletteFor(dark bool, accentRGB uint32, hasAccent bool) FluentPalette {
	if dark {
		p := FluentPalette{
			Dark:             true,
			Surface:          0x2c2c2c,
			HeaderBg:         0x242424,
			Border:           0x454545,
			HoverBg:          0x3a3a3a,
			PressedBg:        0x444444,
			ButtonBg:         0x353535,
			ButtonHoverBg:    0x424242,
			ButtonBorder:     0x4c4c4c,
			TextPrimary:      0xffffff,
			TextSecondary:    0xb4b4b4,
			TextDisabled:     0x707070,
			Divider:          0x3d3d3d,
			Accent:           0x60cdff,
			AccentText:       0x000000,
			AccentSoftBg:     0x1f3a4a,
			StatusRunning:    0x6ccb5f,
			StatusStarting:   0xfce100,
			StatusStopped:    0x8a8a8a,
			StatusError:      0xff99a4,
			NoticeWarnBg:     0x433519,
			NoticeWarnText:   0xfce100,
			NoticeWarnBorder: 0x665022,
			NoticeErrorBg:    0x442726,
			NoticeErrorText:  0xff99a4,
			NoticeErrorBdr:   0x6b3634,
			NoticeInfoBg:     0x253644,
			NoticeInfoText:   0x99ebff,
			NoticeInfoBorder: 0x344d63,
			DangerHoverBg:    0x4a2326,
			DangerText:       0xff99a4,
			ToggleOffTrack:   0x555555,
			ToggleOffKnob:    0xd8d8d8,
			ScrollThumb:      0x666666,
		}
		if hasAccent {
			acc := adjustAccent(accentRGB, true)
			p.Accent = acc
			p.AccentSoftBg = blendRGB(p.Surface, acc, 0.22)
		}
		return p
	}
	p := FluentPalette{
		Dark:             false,
		Surface:          0xf9f9f9,
		HeaderBg:         0xf2f2f2,
		Border:           0xd6d6d6,
		HoverBg:          0xebebeb,
		PressedBg:        0xe0e0e0,
		ButtonBg:         0xffffff,
		ButtonHoverBg:    0xf3f3f3,
		ButtonBorder:     0xdcdcdc,
		TextPrimary:      0x1a1a1a,
		TextSecondary:    0x5c5c5c,
		TextDisabled:     0x9e9e9e,
		Divider:          0xe5e5e5,
		Accent:           0x0067c0,
		AccentText:       0xffffff,
		AccentSoftBg:     0xe8f3fc,
		StatusRunning:    0x0f7b0f,
		StatusStarting:   0x9d5d00,
		StatusStopped:    0x767676,
		StatusError:      0xc42b1c,
		NoticeWarnBg:     0xfff4ce,
		NoticeWarnText:   0x7a4f01,
		NoticeWarnBorder: 0xe8d48b,
		NoticeErrorBg:    0xfde7e9,
		NoticeErrorText:  0xa4262c,
		NoticeErrorBdr:   0xf1b8be,
		NoticeInfoBg:     0xebf4fc,
		NoticeInfoText:   0x005a9e,
		NoticeInfoBorder: 0xbcddf5,
		DangerHoverBg:    0xfde7e9,
		DangerText:       0xc42b1c,
		ToggleOffTrack:   0x8a8a8a,
		ToggleOffKnob:    0xffffff,
		ScrollThumb:      0xb8b8b8,
	}
	if hasAccent {
		acc := adjustAccent(accentRGB, false)
		p.Accent = acc
		p.AccentSoftBg = blendRGB(p.Surface, acc, 0.12)
	}
	return p
}

// rgbToCOLORREF converts 0x00RRGGBB to Win32 COLORREF (0x00BBGGRR).
func rgbToCOLORREF(rgb uint32) uint32 {
	r := (rgb >> 16) & 0xff
	g := (rgb >> 8) & 0xff
	b := rgb & 0xff
	return (b << 16) | (g << 8) | r
}

// rgbToARGB converts 0x00RRGGBB and alpha [0..255] to GDI+ ARGB (0xAARRGGBB).
func rgbToARGB(rgb uint32, alpha uint8) uint32 {
	return (uint32(alpha) << 24) | (rgb & 0xffffff)
}

func relativeLuminance(rgb uint32) float64 {
	r := float64((rgb>>16)&0xff) / 255.0
	g := float64((rgb>>8)&0xff) / 255.0
	b := float64(rgb&0xff) / 255.0
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func blendRGB(base, target uint32, t float64) uint32 {
	br, bg, bb := float64((base>>16)&0xff), float64((base>>8)&0xff), float64(base&0xff)
	tr, tg, tb := float64((target>>16)&0xff), float64((target>>8)&0xff), float64(target&0xff)
	r := uint32(math.Round(br + (tr-br)*t))
	g := uint32(math.Round(bg + (tg-bg)*t))
	b := uint32(math.Round(bb + (tb-bb)*t))
	return (r << 16) | (g << 8) | b
}

// adjustAccent nudges extreme user accent colors toward readable contrast on
// the active Fluent surface.
func adjustAccent(rgb uint32, dark bool) uint32 {
	lum := relativeLuminance(rgb)
	if dark {
		if lum < 0.42 {
			return blendRGB(rgb, 0xffffff, 0.45)
		}
		return rgb
	}
	if lum > 0.45 {
		return blendRGB(rgb, 0x000000, 0.38)
	}
	return rgb
}
