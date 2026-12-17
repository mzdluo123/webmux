//go:build windows

package winui

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type fontSet struct {
	dpi       uint32
	title     windows.Handle
	body      windows.Handle
	bodyBold  windows.Handle
	small     windows.Handle
	smallBold windows.Handle
}

func newFontSet(dpi uint32) fontSet {
	if dpi == 0 {
		dpi = 96
	}
	return fontSet{
		dpi:       dpi,
		title:     createFluentFont(dpi, 14, fwSemiBold),
		body:      createFluentFont(dpi, 13, fwRegular),
		bodyBold:  createFluentFont(dpi, 13, fwSemiBold),
		small:     createFluentFont(dpi, 11, fwRegular),
		smallBold: createFluentFont(dpi, 11, fwSemiBold),
	}
}

func (f *fontSet) Destroy() {
	for _, h := range []*windows.Handle{&f.title, &f.body, &f.bodyBold, &f.small, &f.smallBold} {
		if *h != 0 {
			_, _, _ = procDeleteObject.Call(uintptr(*h))
			*h = 0
		}
	}
}

func createFluentFont(dpi uint32, pxAt96 int, weight int32) windows.Handle {
	lf := logFontW{
		Height:  -scaleDP(pxAt96, dpi),
		Weight:  weight,
		CharSet: defaultCharSet,
		Quality: cleartypeQuality,
	}
	// Microsoft YaHei UI is Windows 10/11's native Simplified Chinese UI font
	// with matching Segoe-style Latin metrics, avoiding mixed Yu Gothic / YaHei
	// glyph weights on English-locale Windows installations.
	copyUTF16(lf.FaceName[:], "Microsoft YaHei UI")
	h, _, _ := procCreateFontIndirect.Call(uintptr(unsafe.Pointer(&lf)))
	return windows.Handle(h)
}

type paintContext struct {
	hdc     uintptr
	palette FluentPalette
	fonts   *fontSet
	layout  PopupLayout
	header  *MenuHeader
	items   []MenuItem
	hover   HitResult
	pressed HitResult
	openSub int
	scrollY int32
}

// paintPopup renders the entire popup menu double-buffered into dstHDC:
// first all anti-aliased GDI+ vector geometry, then ClearType GDI text, then
// an atomic BitBlt onto dstHDC.
func paintPopup(dstHDC uintptr, pc paintContext) {
	w := pc.layout.Width
	h := pc.layout.ViewportHeight
	if w <= 0 || h <= 0 {
		return
	}

	memDC, _, _ := procCreateCompatibleDC.Call(dstHDC)
	if memDC == 0 {
		return
	}
	defer func() { _, _, _ = procDeleteDC.Call(memDC) }()

	bmi := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:       w,
			Height:      -h, // top-down DIB
			Planes:      1,
			BitCount:    32,
			Compression: biRGB,
		},
	}
	var bits uintptr
	dib, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bmi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return
	}
	defer func() { _, _, _ = procDeleteObject.Call(dib) }()

	oldBmp, _, _ := procSelectObject.Call(memDC, dib)
	defer func() { _, _, _ = procSelectObject.Call(memDC, oldBmp) }()

	pc.hdc = memDC

	// Phase 1: Anti-aliased GDI+ shapes & vector glyphs.
	if g := gpBegin(memDC); g != 0 {
		pc.paintVectors(g)
		gpEnd(g)
	}

	// Phase 2: Crisp ClearType GDI text.
	_, _, _ = procSetBkMode.Call(memDC, bkTransparent)
	pc.paintText()

	_, _, _ = procBitBlt.Call(dstHDC, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srcCopy)
}

func (pc *paintContext) paintVectors(g uintptr) {
	p := pc.palette
	dpi := pc.layout.DPI
	w := pc.layout.Width
	h := pc.layout.ViewportHeight

	// Surface background.
	gpFillRect(g, rgbToARGB(p.Surface, 255), 0, 0, w, h)

	// Header card background & status dot (scrolls with content if scrollable).
	if pc.layout.HasHeader && pc.header != nil {
		hr := offsetRectY(pc.layout.HeaderRect, -pc.scrollY)
		if hr.Bottom > 0 && hr.Top < h {
			gpFillRect(g, rgbToARGB(p.HeaderBg, 255), hr.Left, hr.Top, hr.Width(), hr.Height())
			gpFillRect(g, rgbToARGB(p.Divider, 255), hr.Left, hr.Bottom-1, hr.Width(), 1)

			dotCol := statusColor(p, pc.header.Kind)
			dotD := scaleDP(9, dpi)
			haloD := scaleDP(17, dpi)
			dotCX := scaleDP(20, dpi)
			dotCY := hr.Top + scaleDP(20, dpi)
			gpFillEllipse(g, rgbToARGB(dotCol, 48), dotCX-haloD/2, dotCY-haloD/2, haloD, haloD)
			gpFillEllipse(g, rgbToARGB(dotCol, 255), dotCX-dotD/2, dotCY-dotD/2, dotD, dotD)

			noticeR := float32(scaleDP(5, dpi))
			for i, n := range pc.header.Notices {
				if i >= len(pc.layout.NoticeRects) {
					break
				}
				nr := offsetRectY(pc.layout.NoticeRects[i], -pc.scrollY)
				if nr.Bottom <= 0 || nr.Top >= h {
					continue
				}
				bg, fg, bdr := noticeColors(p, n.Kind)
				gpFillRoundedRect(g, rgbToARGB(bg, 255), nr, noticeR)
				gpStrokeRoundedRect(g, rgbToARGB(bdr, 255), nr, noticeR, 1)
				iconSize := scaleDP(12, dpi)
				glyph := GlyphInfo
				if n.Kind != NoticeInfo {
					glyph = GlyphWarn
				}
				drawGlyph(g, glyph, fg, nr.Left+scaleDP(8, dpi), nr.Top+(nr.Height()-iconSize)/2, iconSize)
			}
		}
	}

	// Menu items.
	rowR := float32(scaleDP(5, dpi))
	for i, it := range pc.items {
		if i >= len(pc.layout.RowRects) {
			break
		}
		rr := offsetRectY(pc.layout.RowRects[i], -pc.scrollY)
		if rr.Bottom <= 0 || rr.Top >= h {
			continue
		}
		pc.paintItemVectors(g, i, it, rr, rowR)
	}

	// Scrollbar thumb when scrollable.
	if pc.layout.Scrollable && pc.layout.ContentHeight > pc.layout.ViewportHeight {
		pc.paintScrollbar(g, w, h)
	}

	// Crisp 1px perimeter border (visible on Windows 10 and complements DWM border on Win 11).
	gpFillRect(g, rgbToARGB(p.Border, 255), 0, 0, w, 1)
	gpFillRect(g, rgbToARGB(p.Border, 255), 0, h-1, w, 1)
	gpFillRect(g, rgbToARGB(p.Border, 255), 0, 0, 1, h)
	gpFillRect(g, rgbToARGB(p.Border, 255), w-1, 0, 1, h)
}

func (pc *paintContext) paintItemVectors(g uintptr, i int, it MenuItem, rr Rect, rowR float32) {
	p := pc.palette
	dpi := pc.layout.DPI
	switch it.Kind {
	case ItemSeparator:
		midY := rr.Top + rr.Height()/2
		inset := scaleDP(8, dpi)
		gpFillRect(g, rgbToARGB(p.Divider, 255), rr.Left+inset, midY, rr.Width()-inset*2, 1)

	case ItemSection:
		// Section headers render text only in phase 2.

	case ItemInfo:
		bg, fg, bdr := noticeColors(p, it.NoticeKind)
		box := Rect{Left: rr.Left + scaleDP(4, dpi), Top: rr.Top + scaleDP(2, dpi), Right: rr.Right - scaleDP(4, dpi), Bottom: rr.Bottom - scaleDP(2, dpi)}
		gpFillRoundedRect(g, rgbToARGB(bg, 255), box, rowR)
		gpStrokeRoundedRect(g, rgbToARGB(bdr, 255), box, rowR, 1)
		if it.Glyph != GlyphNone {
			iconSize := scaleDP(12, dpi)
			drawGlyph(g, it.Glyph, fg, box.Left+scaleDP(8, dpi), box.Top+(box.Height()-iconSize)/2, iconSize)
		}

	case ItemServiceBar:
		btnRects := pc.layout.ButtonRects[i]
		for bi, btn := range it.Buttons {
			if bi >= len(btnRects) {
				break
			}
			br := offsetRectY(btnRects[bi], -pc.scrollY)
			hovered := pc.hover.Row == i && pc.hover.Button == bi && btn.Enabled
			pressed := pc.pressed.Row == i && pc.pressed.Button == bi && btn.Enabled
			bg, bdr := p.ButtonBg, p.ButtonBorder
			if pressed {
				bg, bdr = p.PressedBg, p.Accent
			} else if hovered {
				bg, bdr = p.ButtonHoverBg, p.Accent
			}
			gpFillRoundedRect(g, rgbToARGB(bg, 255), br, rowR)
			gpStrokeRoundedRect(g, rgbToARGB(bdr, 255), br, rowR, 1)

			fg := p.TextPrimary
			if !btn.Enabled {
				fg = p.TextDisabled
			} else if hovered {
				fg = p.Accent
			}
			iconSize := scaleDP(11, dpi)
			drawGlyph(g, btn.Glyph, fg, br.Left+scaleDP(14, dpi), br.Top+(br.Height()-iconSize)/2, iconSize)
		}

	default:
		hovered := (pc.hover.Row == i || pc.openSub == i) && it.Enabled
		pressed := pc.pressed.Row == i && it.Enabled
		if it.Emphasis == EmphasisPrimary && it.Enabled && !hovered && !pressed {
			gpFillRoundedRect(g, rgbToARGB(p.AccentSoftBg, 255), rr, rowR)
		}
		if pressed {
			bg := p.PressedBg
			if it.Emphasis == EmphasisDanger {
				bg = p.DangerHoverBg
			}
			gpFillRoundedRect(g, rgbToARGB(bg, 255), rr, rowR)
		} else if hovered {
			bg := p.HoverBg
			if it.Emphasis == EmphasisDanger {
				bg = p.DangerHoverBg
			}
			gpFillRoundedRect(g, rgbToARGB(bg, 255), rr, rowR)
		}
		if hovered && it.Emphasis != EmphasisDanger {
			pillW := scaleDP(3, dpi)
			pillH := scaleDP(16, dpi)
			pillRect := Rect{
				Left:   rr.Left + scaleDP(2, dpi),
				Top:    rr.Top + (rr.Height()-pillH)/2,
				Right:  rr.Left + scaleDP(2, dpi) + pillW,
				Bottom: rr.Top + (rr.Height()+pillH)/2,
			}
			gpFillRoundedRect(g, rgbToARGB(p.Accent, 255), pillRect, float32(pillW)/2)
		}

		fg := itemTextColor(p, it, hovered)
		if it.Kind == ItemRadio {
			drawRadioIndicator(g, p, dpi, rr.Left+scaleDP(11, dpi), rr.Top+rr.Height()/2, it.Checked, it.Enabled)
		} else if it.Glyph != GlyphNone {
			iconSize := scaleDP(14, dpi)
			iconColor := fg
			if it.Emphasis == EmphasisPrimary && it.Enabled {
				iconColor = p.Accent
			}
			drawGlyph(g, it.Glyph, iconColor, rr.Left+scaleDP(11, dpi), rr.Top+(rr.Height()-iconSize)/2, iconSize)
		}

		if it.Kind == ItemToggle {
			drawToggleSwitch(g, p, dpi, rr.Right-scaleDP(10, dpi), rr.Top+rr.Height()/2, it.Checked, it.Enabled)
		}
		if it.Kind == ItemSubmenu {
			chevCol := p.TextSecondary
			if !it.Enabled {
				chevCol = p.TextDisabled
			}
			drawChevronRight(g, chevCol, rr.Right-scaleDP(15, dpi), rr.Top+rr.Height()/2, scaleDP(8, dpi))
		}
	}
}

func (pc *paintContext) paintScrollbar(g uintptr, w, h int32) {
	dpi := pc.layout.DPI
	trackH := h - scaleDP(12, dpi)
	thumbH := int32(float64(trackH) * float64(pc.layout.ViewportHeight) / float64(pc.layout.ContentHeight))
	if minThumb := scaleDP(24, dpi); thumbH < minThumb {
		thumbH = minThumb
	}
	maxScroll := pc.layout.MaxScroll()
	thumbTop := scaleDP(6, dpi)
	if maxScroll > 0 {
		thumbTop += int32(float64(trackH-thumbH) * float64(pc.scrollY) / float64(maxScroll))
	}
	sbW := scaleDP(menuScrollBarWDP-2, dpi)
	sbRect := Rect{
		Left:   w - sbW - scaleDP(2, dpi),
		Top:    thumbTop,
		Right:  w - scaleDP(2, dpi),
		Bottom: thumbTop + thumbH,
	}
	gpFillRoundedRect(g, rgbToARGB(pc.palette.ScrollThumb, 180), sbRect, float32(sbW)/2)
}

func (pc *paintContext) paintText() {
	p := pc.palette
	dpi := pc.layout.DPI
	h := pc.layout.ViewportHeight

	if pc.layout.HasHeader && pc.header != nil {
		hr := offsetRectY(pc.layout.HeaderRect, -pc.scrollY)
		if hr.Bottom > 0 && hr.Top < h {
			titleR := Rect{Left: scaleDP(34, dpi), Top: hr.Top + scaleDP(10, dpi), Right: hr.Right - scaleDP(12, dpi), Bottom: hr.Top + scaleDP(30, dpi)}
			pc.drawText(pc.header.Title, titleR, pc.fonts.title, p.TextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)

			subR := Rect{Left: scaleDP(34, dpi), Top: hr.Top + scaleDP(30, dpi), Right: hr.Right - scaleDP(12, dpi), Bottom: hr.Top + scaleDP(48, dpi)}
			pc.drawText(pc.header.Subtitle, subR, pc.fonts.small, p.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)

			for i, n := range pc.header.Notices {
				if i >= len(pc.layout.NoticeRects) {
					break
				}
				nr := offsetRectY(pc.layout.NoticeRects[i], -pc.scrollY)
				if nr.Bottom <= 0 || nr.Top >= h {
					continue
				}
				_, fg, _ := noticeColors(p, n.Kind)
				textR := Rect{Left: nr.Left + scaleDP(25, dpi), Top: nr.Top, Right: nr.Right - scaleDP(8, dpi), Bottom: nr.Bottom}
				pc.drawText(n.Text, textR, pc.fonts.small, fg, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
			}
		}
	}

	for i, it := range pc.items {
		if i >= len(pc.layout.RowRects) {
			break
		}
		rr := offsetRectY(pc.layout.RowRects[i], -pc.scrollY)
		if rr.Bottom <= 0 || rr.Top >= h {
			continue
		}
		pc.paintItemText(i, it, rr)
	}
}

func (pc *paintContext) paintItemText(i int, it MenuItem, rr Rect) {
	p := pc.palette
	dpi := pc.layout.DPI
	switch it.Kind {
	case ItemSeparator:
		return
	case ItemSection:
		sr := Rect{Left: rr.Left + scaleDP(10, dpi), Top: rr.Top + scaleDP(4, dpi), Right: rr.Right - scaleDP(10, dpi), Bottom: rr.Bottom}
		pc.drawText(it.Title, sr, pc.fonts.smallBold, p.TextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	case ItemInfo:
		_, fg, _ := noticeColors(p, it.NoticeKind)
		left := rr.Left + scaleDP(12, dpi)
		if it.Glyph != GlyphNone {
			left = rr.Left + scaleDP(28, dpi)
		}
		ir := Rect{Left: left, Top: rr.Top + scaleDP(2, dpi), Right: rr.Right - scaleDP(10, dpi), Bottom: rr.Bottom - scaleDP(2, dpi)}
		pc.drawText(it.Title, ir, pc.fonts.small, fg, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	case ItemServiceBar:
		btnRects := pc.layout.ButtonRects[i]
		for bi, btn := range it.Buttons {
			if bi >= len(btnRects) {
				break
			}
			br := offsetRectY(btnRects[bi], -pc.scrollY)
			hovered := pc.hover.Row == i && pc.hover.Button == bi && btn.Enabled
			fg, font := p.TextPrimary, pc.fonts.body
			if !btn.Enabled {
				fg = p.TextDisabled
			} else if hovered {
				fg, font = p.Accent, pc.fonts.bodyBold
			}
			tr := Rect{Left: br.Left + scaleDP(28, dpi), Top: br.Top, Right: br.Right - scaleDP(8, dpi), Bottom: br.Bottom}
			pc.drawText(btn.Label, tr, font, fg, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
		}
	default:
		hovered := (pc.hover.Row == i || pc.openSub == i) && it.Enabled
		fg := itemTextColor(p, it, hovered)
		font := pc.fonts.body
		if (it.Emphasis == EmphasisPrimary || it.Emphasis == EmphasisAccent) && it.Enabled {
			font = pc.fonts.bodyBold
		}
		left := rr.Left + scaleDP(12, dpi)
		if it.Kind == ItemRadio || it.Glyph != GlyphNone {
			left = rr.Left + scaleDP(34, dpi)
		}
		right := rr.Right - scaleDP(12, dpi)
		switch it.Kind {
		case ItemToggle:
			right = rr.Right - scaleDP(54, dpi)
		case ItemSubmenu:
			right = rr.Right - scaleDP(24, dpi)
		}
		if it.Detail != "" {
			detailW := scaleDP(min(displayUnits(it.Detail)*7+10, 120), dpi)
			dr := Rect{Left: max(left+scaleDP(40, dpi), right-detailW), Top: rr.Top, Right: right, Bottom: rr.Bottom}
			detailCol := p.TextSecondary
			if !it.Enabled {
				detailCol = p.TextDisabled
			}
			pc.drawText(it.Detail, dr, pc.fonts.small, detailCol, dtRight|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
			right = dr.Left - scaleDP(6, dpi)
		}
		tr := Rect{Left: left, Top: rr.Top, Right: right, Bottom: rr.Bottom}
		pc.drawText(it.Title, tr, font, fg, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	}
}

func (pc *paintContext) drawText(text string, rect Rect, font windows.Handle, rgb uint32, flags uint32) {
	if text == "" || rect.Width() <= 0 || rect.Height() <= 0 {
		return
	}
	u16 := windows.StringToUTF16(text)
	if len(u16) <= 1 {
		return
	}
	oldFont, _, _ := procSelectObject.Call(pc.hdc, uintptr(font))
	_, _, _ = procSetTextColor.Call(pc.hdc, uintptr(rgbToCOLORREF(rgb)))
	r := rect
	_, _, _ = procDrawTextW.Call(pc.hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&r)), uintptr(flags))
	_, _, _ = procSelectObject.Call(pc.hdc, oldFont)
}

func offsetRectY(r Rect, dy int32) Rect {
	return Rect{Left: r.Left, Top: r.Top + dy, Right: r.Right, Bottom: r.Bottom + dy}
}

func statusColor(p FluentPalette, kind MenuStatusKind) uint32 {
	switch kind {
	case StatusRunning:
		return p.StatusRunning
	case StatusStarting:
		return p.StatusStarting
	case StatusError:
		return p.StatusError
	default:
		return p.StatusStopped
	}
}

func noticeColors(p FluentPalette, kind MenuNoticeKind) (bg, fg, bdr uint32) {
	switch kind {
	case NoticeError:
		return p.NoticeErrorBg, p.NoticeErrorText, p.NoticeErrorBdr
	case NoticeWarn:
		return p.NoticeWarnBg, p.NoticeWarnText, p.NoticeWarnBorder
	default:
		return p.NoticeInfoBg, p.NoticeInfoText, p.NoticeInfoBorder
	}
}

func itemTextColor(p FluentPalette, it MenuItem, hovered bool) uint32 {
	if !it.Enabled {
		return p.TextDisabled
	}
	switch it.Emphasis {
	case EmphasisPrimary, EmphasisAccent:
		return p.Accent
	case EmphasisDanger:
		if hovered {
			return p.DangerText
		}
		return p.TextPrimary
	default:
		return p.TextPrimary
	}
}
