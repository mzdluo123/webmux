//go:build windows

package winui

import (
	"math"
	"unsafe"
)

// GDI+ vector primitives using exclusively integer/pointer arguments so every
// call is ABI-safe under CGO_ENABLED=0 on both windows/amd64 and windows/arm64.

func gpBegin(hdc uintptr) uintptr {
	if procGdipCreateFromHDC.Find() != nil {
		return 0
	}
	var g uintptr
	if st, _, _ := procGdipCreateFromHDC.Call(hdc, uintptr(unsafe.Pointer(&g))); st != 0 || g == 0 {
		return 0
	}
	_, _, _ = procGdipSetSmoothing.Call(g, smoothingModeAntiAlias)
	_, _, _ = procGdipSetPixelOffset.Call(g, pixelOffsetModeHigh)
	return g
}

func gpEnd(g uintptr) {
	if g != 0 {
		_, _, _ = procGdipDeleteGraphics.Call(g)
	}
}

func gpWithBrush(argb uint32, fn func(brush uintptr)) {
	var b uintptr
	if st, _, _ := procGdipCreateSolidFill.Call(uintptr(argb), uintptr(unsafe.Pointer(&b))); st != 0 || b == 0 {
		return
	}
	defer func() { _, _, _ = procGdipDeleteBrush.Call(b) }()
	fn(b)
}

func gpFillRect(g uintptr, argb uint32, x, y, w, h int32) {
	if w <= 0 || h <= 0 {
		return
	}
	gpWithBrush(argb, func(b uintptr) {
		_, _, _ = procGdipFillRectangleI.Call(g, b, uintptr(x), uintptr(y), uintptr(w), uintptr(h))
	})
}

func gpFillEllipse(g uintptr, argb uint32, x, y, w, h int32) {
	if w <= 0 || h <= 0 {
		return
	}
	gpWithBrush(argb, func(b uintptr) {
		_, _, _ = procGdipFillEllipseI.Call(g, b, uintptr(x), uintptr(y), uintptr(w), uintptr(h))
	})
}

func gpFillPolygon(g uintptr, argb uint32, pts []gpPointF) {
	if len(pts) < 3 {
		return
	}
	var path uintptr
	if st, _, _ := procGdipCreatePath.Call(fillModeAlternate, uintptr(unsafe.Pointer(&path))); st != 0 || path == 0 {
		return
	}
	defer func() { _, _, _ = procGdipDeletePath.Call(path) }()
	_, _, _ = procGdipAddPathPolygon.Call(path, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	gpWithBrush(argb, func(b uintptr) {
		_, _, _ = procGdipFillPath.Call(g, b, path)
	})
}

// addRoundedRectBeziers appends a closed rounded-rectangle figure to path using
// four cubic Bézier corner arcs (kappa = 0.55228475).
func addRoundedRectBeziers(path uintptr, x, y, w, h, r float32) {
	if w <= 0 || h <= 0 {
		return
	}
	maxR := w / 2
	if h/2 < maxR {
		maxR = h / 2
	}
	if r > maxR {
		r = maxR
	}
	if r < 0.5 {
		pts := []gpPointF{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
		_, _, _ = procGdipAddPathPolygon.Call(path, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
		return
	}
	const kappa = 0.55228475
	k := r * kappa
	x0, y0 := x, y
	x1, y1 := x+w, y+h

	pts := []gpPointF{
		// Top-right corner
		{x1 - r, y0},
		{x1 - r + k, y0},
		{x1, y0 + r - k},
		{x1, y0 + r},
		// Bottom-right corner
		{x1, y1 - r},
		{x1, y1 - r + k},
		{x1 - r + k, y1},
		{x1 - r, y1},
		// Bottom-left corner
		{x0 + r, y1},
		{x0 + r - k, y1},
		{x0, y1 - r + k},
		{x0, y1 - r},
		// Top-left corner
		{x0, y0 + r},
		{x0, y0 + r - k},
		{x0 + r - k, y0},
		{x0 + r, y0},
	}
	_, _, _ = procGdipStartPathFigure.Call(path)
	_, _, _ = procGdipAddPathBeziers.Call(path, uintptr(unsafe.Pointer(&pts[0])), 4)
	_, _, _ = procGdipAddPathBeziers.Call(path, uintptr(unsafe.Pointer(&pts[4])), 4)
	_, _, _ = procGdipAddPathBeziers.Call(path, uintptr(unsafe.Pointer(&pts[8])), 4)
	_, _, _ = procGdipAddPathBeziers.Call(path, uintptr(unsafe.Pointer(&pts[12])), 4)
	_, _, _ = procGdipClosePathFigure.Call(path)
}

func gpFillRoundedRect(g uintptr, argb uint32, rect Rect, radius float32) {
	if rect.Width() <= 0 || rect.Height() <= 0 {
		return
	}
	var path uintptr
	if st, _, _ := procGdipCreatePath.Call(fillModeAlternate, uintptr(unsafe.Pointer(&path))); st != 0 || path == 0 {
		return
	}
	defer func() { _, _, _ = procGdipDeletePath.Call(path) }()
	addRoundedRectBeziers(path, float32(rect.Left), float32(rect.Top), float32(rect.Width()), float32(rect.Height()), radius)
	gpWithBrush(argb, func(b uintptr) {
		_, _, _ = procGdipFillPath.Call(g, b, path)
	})
}

// gpStrokeRoundedRect draws an anti-aliased rounded border using an
// alternate-fill compound path (outer rounded rect minus inner rounded rect).
func gpStrokeRoundedRect(g uintptr, argb uint32, rect Rect, radius, thickness float32) {
	if rect.Width() <= 0 || rect.Height() <= 0 || thickness <= 0 {
		return
	}
	var path uintptr
	if st, _, _ := procGdipCreatePath.Call(fillModeAlternate, uintptr(unsafe.Pointer(&path))); st != 0 || path == 0 {
		return
	}
	defer func() { _, _, _ = procGdipDeletePath.Call(path) }()
	addRoundedRectBeziers(path, float32(rect.Left), float32(rect.Top), float32(rect.Width()), float32(rect.Height()), radius)
	inW := float32(rect.Width()) - 2*thickness
	inH := float32(rect.Height()) - 2*thickness
	if inW > 0 && inH > 0 {
		inR := radius - thickness
		if inR < 0 {
			inR = 0
		}
		addRoundedRectBeziers(path, float32(rect.Left)+thickness, float32(rect.Top)+thickness, inW, inH, inR)
	}
	gpWithBrush(argb, func(b uintptr) {
		_, _, _ = procGdipFillPath.Call(g, b, path)
	})
}

func gpStrokeSegment(g uintptr, argb uint32, x1, y1, x2, y2, thickness float32) {
	dx := float64(x2 - x1)
	dy := float64(y2 - y1)
	dist := math.Hypot(dx, dy)
	if dist < 0.001 {
		return
	}
	half := float64(thickness) / 2
	nx := float32(-dy / dist * half)
	ny := float32(dx / dist * half)
	pts := []gpPointF{
		{x1 + nx, y1 + ny},
		{x2 + nx, y2 + ny},
		{x2 - nx, y2 - ny},
		{x1 - nx, y1 - ny},
	}
	gpFillPolygon(g, argb, pts)
}

func gpStrokePolyline(g uintptr, argb uint32, pts []gpPointF, thickness float32) {
	for i := 0; i+1 < len(pts); i++ {
		gpStrokeSegment(g, argb, pts[i].X, pts[i].Y, pts[i+1].X, pts[i+1].Y, thickness)
	}
}

func drawToggleSwitch(g uintptr, p FluentPalette, dpi uint32, rightEdge, centerY int32, on, enabled bool) {
	tw := scaleDP(34, dpi)
	th := scaleDP(18, dpi)
	knobD := scaleDP(12, dpi)
	pad := scaleDP(3, dpi)
	track := Rect{Left: rightEdge - tw, Top: centerY - th/2, Right: rightEdge, Bottom: centerY + th/2}
	if on {
		col := p.Accent
		if !enabled {
			col = p.TextDisabled
		}
		gpFillRoundedRect(g, rgbToARGB(col, 255), track, float32(th)/2)
		knobCol := p.AccentText
		if !enabled {
			knobCol = p.Surface
		}
		gpFillEllipse(g, rgbToARGB(knobCol, 255), track.Right-pad-knobD, centerY-knobD/2, knobD, knobD)
		return
	}
	borderCol, knobCol := p.ToggleOffTrack, p.ToggleOffKnob
	if !enabled {
		borderCol, knobCol = p.TextDisabled, p.TextDisabled
	}
	gpStrokeRoundedRect(g, rgbToARGB(borderCol, 255), track, float32(th)/2, float32(scaleDP(1, dpi)))
	if p.Dark {
		gpFillEllipse(g, rgbToARGB(knobCol, 255), track.Left+pad, centerY-knobD/2, knobD, knobD)
	} else {
		gpFillEllipse(g, rgbToARGB(borderCol, 255), track.Left+pad, centerY-knobD/2, knobD, knobD)
	}
}

func drawRadioIndicator(g uintptr, p FluentPalette, dpi uint32, leftEdge, centerY int32, checked, enabled bool) {
	outer := scaleDP(14, dpi)
	inner := scaleDP(6, dpi)
	x, y := leftEdge, centerY-outer/2
	r := Rect{Left: x, Top: y, Right: x + outer, Bottom: y + outer}
	if checked {
		col := p.Accent
		if !enabled {
			col = p.TextDisabled
		}
		gpFillRoundedRect(g, rgbToARGB(col, 255), r, float32(outer)/2)
		dotCol := p.AccentText
		if !enabled {
			dotCol = p.Surface
		}
		gpFillEllipse(g, rgbToARGB(dotCol, 255), x+(outer-inner)/2, y+(outer-inner)/2, inner, inner)
		return
	}
	bdr := p.TextSecondary
	if !enabled {
		bdr = p.TextDisabled
	}
	gpStrokeRoundedRect(g, rgbToARGB(bdr, 255), r, float32(outer)/2, float32(scaleDP(1, dpi)))
}

func drawChevronRight(g uintptr, rgb uint32, cx, cy, size int32) {
	s, x, y := float32(size), float32(cx), float32(cy)
	t := float32(math.Max(1.3, float64(size)*0.16))
	gpStrokePolyline(g, rgbToARGB(rgb, 255), []gpPointF{
		{x - s*0.25, y - s*0.45},
		{x + s*0.25, y},
		{x - s*0.25, y + s*0.45},
	}, t)
}

// drawGlyph renders geometric Fluent vector icons inside [x, x+size] x [y, y+size].
func drawGlyph(g uintptr, glyph MenuGlyph, rgb uint32, x, y, size int32) {
	if glyph == GlyphNone || size <= 0 {
		return
	}
	argb := rgbToARGB(rgb, 255)
	fx, fy, s := float32(x), float32(y), float32(size)
	t := float32(math.Max(1.35, float64(size)*0.115))

	switch glyph {
	case GlyphPlay:
		gpFillPolygon(g, argb, []gpPointF{{fx + s*0.22, fy + s*0.14}, {fx + s*0.86, fy + s*0.50}, {fx + s*0.22, fy + s*0.86}})
	case GlyphStop:
		box := Rect{Left: x + size/5, Top: y + size/5, Right: x + size - size/5, Bottom: y + size - size/5}
		gpFillRoundedRect(g, argb, box, s*0.14)
	case GlyphRefresh:
		ring := Rect{Left: x + 1, Top: y + 1, Right: x + size - 1, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, ring, float32(size)/2, t)
		gpFillPolygon(g, argb, []gpPointF{{fx + s*0.62, fy + s*0.02}, {fx + s*0.98, fy + s*0.18}, {fx + s*0.64, fy + s*0.36}})
	case GlyphOpen:
		box := Rect{Left: x + 1, Top: y + size/4, Right: x + size - size/4, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, box, s*0.15, t)
		gpStrokeSegment(g, argb, fx+s*0.45, fy+s*0.55, fx+s*0.90, fy+s*0.10, t)
		gpStrokePolyline(g, argb, []gpPointF{{fx + s*0.56, fy + s*0.10}, {fx + s*0.90, fy + s*0.10}, {fx + s*0.90, fy + s*0.44}}, t)
	case GlyphLink:
		r1 := Rect{Left: x + 1, Top: y + size/3, Right: x + size*6/10, Bottom: y + size - size/5}
		r2 := Rect{Left: x + size*4/10, Top: y + size/5, Right: x + size - 1, Bottom: y + size*2/3}
		gpStrokeRoundedRect(g, argb, r1, s*0.22, t)
		gpStrokeRoundedRect(g, argb, r2, s*0.22, t)
	case GlyphKey:
		ring := Rect{Left: x + 1, Top: y + size/4, Right: x + size/2 + 1, Bottom: y + size*3/4}
		gpStrokeRoundedRect(g, argb, ring, float32(ring.Height())/2, t)
		gpStrokeSegment(g, argb, fx+s*0.50, fy+s*0.50, fx+s*0.95, fy+s*0.50, t)
		gpStrokeSegment(g, argb, fx+s*0.76, fy+s*0.50, fx+s*0.76, fy+s*0.72, t)
		gpStrokeSegment(g, argb, fx+s*0.92, fy+s*0.50, fx+s*0.92, fy+s*0.70, t)
	case GlyphGlobe:
		outer := Rect{Left: x + 1, Top: y + 1, Right: x + size - 1, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, outer, float32(size)/2, t)
		gpStrokeSegment(g, argb, fx+s*0.10, fy+s*0.50, fx+s*0.90, fy+s*0.50, t*0.85)
		mid := Rect{Left: x + size/3, Top: y + 1, Right: x + size*2/3, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, mid, float32(mid.Width())/2, t*0.85)
	case GlyphLAN:
		top := Rect{Left: x + size/4, Top: y + 1, Right: x + size*3/4, Bottom: y + size/2 - 1}
		gpStrokeRoundedRect(g, argb, top, s*0.12, t)
		gpStrokeSegment(g, argb, fx+s*0.50, fy+s*0.48, fx+s*0.50, fy+s*0.76, t)
		gpStrokeSegment(g, argb, fx+s*0.16, fy+s*0.76, fx+s*0.84, fy+s*0.76, t)
		gpFillEllipse(g, argb, x+size/8, y+size*3/4-1, size/4, size/4)
		gpFillEllipse(g, argb, x+size*5/8, y+size*3/4-1, size/4, size/4)
	case GlyphShield:
		gpStrokePolyline(g, argb, []gpPointF{
			{fx + s*0.50, fy + s*0.08}, {fx + s*0.88, fy + s*0.24}, {fx + s*0.82, fy + s*0.66},
			{fx + s*0.50, fy + s*0.92}, {fx + s*0.18, fy + s*0.66}, {fx + s*0.12, fy + s*0.24},
			{fx + s*0.50, fy + s*0.08},
		}, t)
	case GlyphDownload:
		gpStrokeSegment(g, argb, fx+s*0.50, fy+s*0.12, fx+s*0.50, fy+s*0.68, t)
		gpStrokePolyline(g, argb, []gpPointF{{fx + s*0.26, fy + s*0.48}, {fx + s*0.50, fy + s*0.72}, {fx + s*0.74, fy + s*0.48}}, t)
		gpStrokeSegment(g, argb, fx+s*0.16, fy+s*0.88, fx+s*0.84, fy+s*0.88, t)
	case GlyphUpdate:
		gpStrokeSegment(g, argb, fx+s*0.50, fy+s*0.84, fx+s*0.50, fy+s*0.22, t)
		gpStrokePolyline(g, argb, []gpPointF{{fx + s*0.24, fy + s*0.46}, {fx + s*0.50, fy + s*0.18}, {fx + s*0.76, fy + s*0.46}}, t)
		gpStrokeSegment(g, argb, fx+s*0.20, fy+s*0.90, fx+s*0.80, fy+s*0.90, t)
	case GlyphLog:
		doc := Rect{Left: x + size/6, Top: y + 1, Right: x + size - size/6, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, doc, s*0.12, t)
		gpStrokeSegment(g, argb, fx+s*0.32, fy+s*0.34, fx+s*0.68, fy+s*0.34, t*0.9)
		gpStrokeSegment(g, argb, fx+s*0.32, fy+s*0.54, fx+s*0.68, fy+s*0.54, t*0.9)
		gpStrokeSegment(g, argb, fx+s*0.32, fy+s*0.74, fx+s*0.56, fy+s*0.74, t*0.9)
	case GlyphConfig, GlyphSettings:
		gpStrokeSegment(g, argb, fx+s*0.12, fy+s*0.28, fx+s*0.88, fy+s*0.28, t*0.9)
		gpStrokeSegment(g, argb, fx+s*0.12, fy+s*0.72, fx+s*0.88, fy+s*0.72, t*0.9)
		knob := max(size/4, 3)
		gpFillEllipse(g, argb, x+size/4, y+size*28/100-knob/2, knob, knob)
		gpFillEllipse(g, argb, x+size*55/100, y+size*72/100-knob/2, knob, knob)
	case GlyphServer:
		top := Rect{Left: x + 1, Top: y + size/8, Right: x + size - 1, Bottom: y + size/2 - 1}
		bot := Rect{Left: x + 1, Top: y + size/2 + 1, Right: x + size - 1, Bottom: y + size - size/8}
		gpStrokeRoundedRect(g, argb, top, s*0.14, t)
		gpStrokeRoundedRect(g, argb, bot, s*0.14, t)
		d := max(size/7, 2)
		gpFillEllipse(g, argb, top.Right-d*2-1, top.Top+(top.Height()-d)/2, d, d)
		gpFillEllipse(g, argb, bot.Right-d*2-1, bot.Top+(bot.Height()-d)/2, d, d)
	case GlyphAutostart:
		ring := Rect{Left: x + 1, Top: y + 1, Right: x + size - 1, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, ring, float32(size)/2, t)
		gpFillPolygon(g, argb, []gpPointF{{fx + s*0.40, fy + s*0.30}, {fx + s*0.74, fy + s*0.50}, {fx + s*0.40, fy + s*0.70}})
	case GlyphExit:
		gpStrokePolyline(g, argb, []gpPointF{
			{fx + s*0.54, fy + s*0.14}, {fx + s*0.18, fy + s*0.14},
			{fx + s*0.18, fy + s*0.86}, {fx + s*0.54, fy + s*0.86},
		}, t)
		gpStrokeSegment(g, argb, fx+s*0.44, fy+s*0.50, fx+s*0.88, fy+s*0.50, t)
		gpStrokePolyline(g, argb, []gpPointF{{fx + s*0.68, fy + s*0.30}, {fx + s*0.88, fy + s*0.50}, {fx + s*0.68, fy + s*0.70}}, t)
	case GlyphInfo:
		ring := Rect{Left: x + 1, Top: y + 1, Right: x + size - 1, Bottom: y + size - 1}
		gpStrokeRoundedRect(g, argb, ring, float32(size)/2, t)
		d := max(size/6, 2)
		gpFillEllipse(g, argb, x+(size-d)/2, y+size/4, d, d)
		gpStrokeSegment(g, argb, fx+s*0.50, fy+s*0.48, fx+s*0.50, fy+s*0.76, t)
	case GlyphWarn:
		gpStrokePolyline(g, argb, []gpPointF{
			{fx + s*0.50, fy + s*0.10}, {fx + s*0.92, fy + s*0.86},
			{fx + s*0.08, fy + s*0.86}, {fx + s*0.50, fy + s*0.10},
		}, t)
		gpStrokeSegment(g, argb, fx+s*0.50, fy+s*0.36, fx+s*0.50, fy+s*0.60, t)
		d := max(size/7, 2)
		gpFillEllipse(g, argb, x+(size-d)/2, y+size*70/100, d, d)
	}
}
