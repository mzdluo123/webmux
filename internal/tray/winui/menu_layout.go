package winui

// Rect mirrors Win32 RECT in pixels.
type Rect struct {
	Left, Top, Right, Bottom int32
}

func (r Rect) Width() int32  { return r.Right - r.Left }
func (r Rect) Height() int32 { return r.Bottom - r.Top }

func (r Rect) Contains(x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// Point mirrors Win32 POINT in pixels.
type Point struct {
	X, Y int32
}

// HitResult identifies which row (and segmented button, if any) lies under a point.
type HitResult struct {
	Row    int
	Button int
}

var hitNone = HitResult{Row: -1, Button: -1}

// PopupLayout holds the scaled pixel geometry of a single popup menu window.
type PopupLayout struct {
	DPI            uint32
	Width          int32
	ContentHeight  int32
	ViewportHeight int32
	Scrollable     bool
	Padding        int32
	HeaderRect     Rect
	HasHeader      bool
	NoticeRects    []Rect
	RowRects       []Rect
	ButtonRects    map[int][]Rect
}

const (
	rootMenuWidthDP    = 312
	submenuMinWidthDP  = 248
	submenuMaxWidthDP  = 400
	menuOuterPadDP     = 6
	menuRowHeightDP    = 34
	menuSectionHDP     = 24
	menuSeparatorHDP   = 9
	menuServiceBarHDP  = 38
	menuNoticeHDP      = 28
	menuHeaderBaseHDP  = 54
	menuInfoRowHDP     = 30
	menuNoticeGapDP    = 5
	menuScrollBarWDP   = 6
	menuTaskbarGapDP   = 8
	menuSubmenuOverlap = 4
)

// scaleDP scales a 96-DPI logical pixel count to physical pixels for dpi.
func scaleDP(dp int, dpi uint32) int32 {
	if dpi == 0 {
		dpi = 96
	}
	if dp == 0 {
		return 0
	}
	neg := dp < 0
	if neg {
		dp = -dp
	}
	px := (dp*int(dpi) + 48) / 96
	if px == 0 {
		px = 1
	}
	if neg {
		return -int32(px)
	}
	return int32(px)
}

// estimateSubmenuWidthDP picks a readable width for a submenu based on its
// longest entry while staying clamped inside [submenuMinWidthDP, submenuMaxWidthDP].
func estimateSubmenuWidthDP(items []MenuItem) int {
	maxUnits := 0
	for _, it := range items {
		units := displayUnits(it.Title)
		if it.Detail != "" {
			units += displayUnits(it.Detail) + 3
		}
		if units > maxUnits {
			maxUnits = units
		}
	}
	// ~7dp per ASCII unit (14dp per CJK rune) plus icon, padding and indicator.
	w := maxUnits*7 + 84
	if w < submenuMinWidthDP {
		return submenuMinWidthDP
	}
	if w > submenuMaxWidthDP {
		return submenuMaxWidthDP
	}
	return w
}

func displayUnits(s string) int {
	n := 0
	for _, r := range s {
		if r > 0x7f {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// LayoutPopup computes the pixel geometry of a popup menu (root with header, or
// submenu without header) at the given DPI and maximum viewport height.
func LayoutPopup(header *MenuHeader, items []MenuItem, widthDP int, dpi uint32, maxHeightPx int32) PopupLayout {
	if dpi == 0 {
		dpi = 96
	}
	if widthDP <= 0 {
		widthDP = estimateSubmenuWidthDP(items)
	}
	pad := scaleDP(menuOuterPadDP, dpi)
	w := scaleDP(widthDP, dpi)
	layout := PopupLayout{
		DPI:         dpi,
		Width:       w,
		Padding:     pad,
		RowRects:    make([]Rect, len(items)),
		ButtonRects: make(map[int][]Rect),
	}

	y := int32(0)
	if header != nil {
		layout.HasHeader = true
		headerPadX := scaleDP(12, dpi)
		headerPadBottom := scaleDP(8, dpi)
		baseH := scaleDP(menuHeaderBaseHDP, dpi)
		noticeH := scaleDP(menuNoticeHDP, dpi)
		noticeGap := scaleDP(menuNoticeGapDP, dpi)

		curY := baseH
		if len(header.Notices) > 0 {
			layout.NoticeRects = make([]Rect, len(header.Notices))
			for i := range header.Notices {
				layout.NoticeRects[i] = Rect{
					Left:   headerPadX,
					Top:    curY,
					Right:  w - headerPadX,
					Bottom: curY + noticeH,
				}
				curY += noticeH + noticeGap
			}
			curY += headerPadBottom - noticeGap
		}
		layout.HeaderRect = Rect{Left: 0, Top: 0, Right: w, Bottom: curY}
		y = curY + pad
	} else {
		y = pad
	}

	rowLeft := pad
	rowRight := w - pad

	for i, it := range items {
		var h int32
		switch it.Kind {
		case ItemSeparator:
			h = scaleDP(menuSeparatorHDP, dpi)
		case ItemSection:
			h = scaleDP(menuSectionHDP, dpi)
		case ItemServiceBar:
			h = scaleDP(menuServiceBarHDP, dpi)
		case ItemInfo:
			h = scaleDP(menuInfoRowHDP, dpi)
		default:
			h = scaleDP(menuRowHeightDP, dpi)
		}
		rect := Rect{Left: rowLeft, Top: y, Right: rowRight, Bottom: y + h}
		layout.RowRects[i] = rect

		if it.Kind == ItemServiceBar && len(it.Buttons) > 0 {
			gap := scaleDP(6, dpi)
			insetX := scaleDP(6, dpi)
			insetY := scaleDP(3, dpi)
			totalW := (rect.Right - insetX) - (rect.Left + insetX) - gap*int32(len(it.Buttons)-1)
			btnW := totalW / int32(len(it.Buttons))
			rects := make([]Rect, len(it.Buttons))
			bx := rect.Left + insetX
			for bi := range it.Buttons {
				right := bx + btnW
				if bi == len(it.Buttons)-1 {
					right = rect.Right - insetX
				}
				rects[bi] = Rect{
					Left:   bx,
					Top:    rect.Top + insetY,
					Right:  right,
					Bottom: rect.Bottom - insetY,
				}
				bx = right + gap
			}
			layout.ButtonRects[i] = rects
		}

		y += h
	}

	layout.ContentHeight = y + pad
	layout.ViewportHeight = layout.ContentHeight
	if maxHeightPx > 0 && layout.ContentHeight > maxHeightPx {
		layout.ViewportHeight = maxHeightPx
		layout.Scrollable = true
	}
	return layout
}

// MaxScroll returns the largest valid vertical scroll offset in pixels.
func (l PopupLayout) MaxScroll() int32 {
	if !l.Scrollable || l.ContentHeight <= l.ViewportHeight {
		return 0
	}
	return l.ContentHeight - l.ViewportHeight
}

// ClampScroll clamps scrollY into [0, MaxScroll()].
func (l PopupLayout) ClampScroll(scrollY int32) int32 {
	if scrollY < 0 {
		return 0
	}
	if maxS := l.MaxScroll(); scrollY > maxS {
		return maxS
	}
	return scrollY
}

// HitTest locates the interactive row (and segmented button index) at client
// coordinates (x, y) considering the vertical scroll offset.
func HitTest(layout PopupLayout, items []MenuItem, x, y, scrollY int32) HitResult {
	if x < 0 || x >= layout.Width || y < 0 || y >= layout.ViewportHeight {
		return hitNone
	}
	cy := y + scrollY
	for i, r := range layout.RowRects {
		if i >= len(items) || !r.Contains(x, cy) {
			continue
		}
		if items[i].Kind == ItemServiceBar {
			for bi, br := range layout.ButtonRects[i] {
				if br.Contains(x, cy) && bi < len(items[i].Buttons) && items[i].Buttons[bi].Enabled {
					return HitResult{Row: i, Button: bi}
				}
			}
			return hitNone
		}
		if items[i].Focusable() {
			return HitResult{Row: i, Button: -1}
		}
		return hitNone
	}
	return hitNone
}

// PositionRootPopup anchors the root popup relative to the tray icon rectangle
// (or cursor point) while staying fully inside workArea with breathing gap.
func PositionRootPopup(anchor Rect, popupW, popupH int32, workArea Rect, gap int32) Point {
	// Center horizontally on the tray icon, then clamp inside workArea.
	cx := (anchor.Left + anchor.Right) / 2
	x := cx - popupW/2
	if x+popupW > workArea.Right-gap {
		x = workArea.Right - gap - popupW
	}
	if x < workArea.Left+gap {
		x = workArea.Left + gap
	}

	// Open above the anchor when the taskbar sits along the bottom, below when
	// along the top, and clamp inside workArea.
	midY := (workArea.Top + workArea.Bottom) / 2
	anchorMidY := (anchor.Top + anchor.Bottom) / 2
	var y int32
	if anchorMidY >= midY {
		y = anchor.Top - gap - popupH
		if y < workArea.Top+gap {
			y = workArea.Bottom - gap - popupH
		}
	} else {
		y = anchor.Bottom + gap
		if y+popupH > workArea.Bottom-gap {
			y = workArea.Top + gap
		}
	}
	if y+popupH > workArea.Bottom-gap {
		y = workArea.Bottom - gap - popupH
	}
	if y < workArea.Top+gap {
		y = workArea.Top + gap
	}
	return Point{X: x, Y: y}
}

// PositionSubmenuPopup cascades a submenu beside its parent row, flipping to
// the left edge when there is insufficient room on the right.
func PositionSubmenuPopup(parentWindow, parentRowScreen Rect, subW, subH int32, workArea Rect, pad, overlap int32) Point {
	x := parentWindow.Right - overlap
	if x+subW > workArea.Right-pad {
		x = parentWindow.Left - subW + overlap
	}
	if x < workArea.Left+pad {
		x = workArea.Left + pad
	}
	if x+subW > workArea.Right-pad {
		x = workArea.Right - pad - subW
	}

	y := parentRowScreen.Top - pad
	if y+subH > workArea.Bottom-pad {
		y = workArea.Bottom - pad - subH
	}
	if y < workArea.Top+pad {
		y = workArea.Top + pad
	}
	return Point{X: x, Y: y}
}

// NextFocusable moves keyboard focus by delta (+1 or -1), wrapping around and
// skipping non-focusable rows.
func NextFocusable(items []MenuItem, currentRow int, delta int) HitResult {
	n := len(items)
	if n == 0 || delta == 0 {
		return hitNone
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	start := currentRow
	if start < 0 || start >= n {
		if step > 0 {
			start = -1
		} else {
			start = n
		}
	}
	for i := 1; i <= n; i++ {
		idx := (start + i*step + n*2) % n
		if items[idx].Focusable() {
			return HitResult{Row: idx, Button: firstEnabledButton(items[idx])}
		}
	}
	return hitNone
}

// EdgeFocusable returns the first (fromStart=true) or last focusable item.
func EdgeFocusable(items []MenuItem, fromStart bool) HitResult {
	if fromStart {
		return NextFocusable(items, -1, 1)
	}
	return NextFocusable(items, len(items), -1)
}

func firstEnabledButton(it MenuItem) int {
	if it.Kind != ItemServiceBar {
		return -1
	}
	for i, b := range it.Buttons {
		if b.Enabled {
			return i
		}
	}
	return -1
}

// NextButtonInRow moves focus horizontally between enabled buttons inside an
// ItemServiceBar row. Returns -1 when the row is not a service bar or has no
// enabled neighbor in that direction.
func NextButtonInRow(it MenuItem, currentButton, delta int) int {
	if it.Kind != ItemServiceBar || len(it.Buttons) == 0 || delta == 0 {
		return -1
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	for i := currentButton + step; i >= 0 && i < len(it.Buttons); i += step {
		if it.Buttons[i].Enabled {
			return i
		}
	}
	return -1
}

// ScrollIntoView adjusts scrollY so layout.RowRects[row] is fully visible.
func ScrollIntoView(layout PopupLayout, row int, scrollY int32) int32 {
	if !layout.Scrollable || row < 0 || row >= len(layout.RowRects) {
		return 0
	}
	r := layout.RowRects[row]
	pad := layout.Padding
	if r.Top-pad < scrollY {
		return layout.ClampScroll(r.Top - pad)
	}
	if r.Bottom+pad > scrollY+layout.ViewportHeight {
		return layout.ClampScroll(r.Bottom + pad - layout.ViewportHeight)
	}
	return layout.ClampScroll(scrollY)
}
