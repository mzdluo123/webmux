package winui

import "testing"

func TestLayoutPopupAndHitTestAtMultipleDPIs(t *testing.T) {
	hdr := MenuHeader{
		Kind:     StatusRunning,
		Title:    "运行中 · 2 个会话",
		Subtitle: "Windows 原生",
		Notices:  []MenuNotice{{Kind: NoticeWarn, Text: "提示"}},
	}
	items := []MenuItem{
		{
			ID:   "service-bar",
			Kind: ItemServiceBar,
			Buttons: []MenuButton{
				{Label: "启动", Enabled: false, Action: ActionStart},
				{Label: "停止", Enabled: true, Action: ActionStop},
				{Label: "重启", Enabled: true, Action: ActionRestart},
			},
		},
		{Kind: ItemSeparator},
		{ID: "open", Kind: ItemAction, Title: "打开 WebMux", Enabled: true, Action: ActionOpenLocal},
		{ID: "disabled", Kind: ItemAction, Title: "禁用项", Enabled: false, Action: ActionCopyToken},
		{ID: "quit", Kind: ItemAction, Title: "退出", Enabled: true, Action: ActionQuit},
	}

	l96 := LayoutPopup(&hdr, items, rootMenuWidthDP, 96, 900)
	l144 := LayoutPopup(&hdr, items, rootMenuWidthDP, 144, 1400)
	if l144.Width <= l96.Width || l144.ContentHeight <= l96.ContentHeight {
		t.Fatalf("150%% DPI layout (%dx%d) should exceed 100%% DPI (%dx%d)",
			l144.Width, l144.ContentHeight, l96.Width, l96.ContentHeight)
	}
	if l96.Scrollable {
		t.Fatal("96 DPI layout should not be scrollable within 900px")
	}

	// Hit-test disabled button 0 vs enabled button 1 in service bar.
	b0 := l96.ButtonRects[0][0]
	if hit := HitTest(l96, items, (b0.Left+b0.Right)/2, (b0.Top+b0.Bottom)/2, 0); hit != hitNone {
		t.Fatalf("disabled button hit = %+v, want hitNone", hit)
	}
	b1 := l96.ButtonRects[0][1]
	if hit := HitTest(l96, items, (b1.Left+b1.Right)/2, (b1.Top+b1.Bottom)/2, 0); hit != (HitResult{Row: 0, Button: 1}) {
		t.Fatalf("enabled button hit = %+v, want {Row:0 Button:1}", hit)
	}

	// Hit-test separator & disabled action should return hitNone.
	sep := l96.RowRects[1]
	if hit := HitTest(l96, items, (sep.Left+sep.Right)/2, (sep.Top+sep.Bottom)/2, 0); hit != hitNone {
		t.Fatalf("separator hit = %+v, want hitNone", hit)
	}
	dis := l96.RowRects[3]
	if hit := HitTest(l96, items, (dis.Left+dis.Right)/2, (dis.Top+dis.Bottom)/2, 0); hit != hitNone {
		t.Fatalf("disabled row hit = %+v, want hitNone", hit)
	}

	// Hit-test enabled row.
	open := l96.RowRects[2]
	if hit := HitTest(l96, items, (open.Left+open.Right)/2, (open.Top+open.Bottom)/2, 0); hit != (HitResult{Row: 2, Button: -1}) {
		t.Fatalf("open row hit = %+v, want {Row:2 Button:-1}", hit)
	}

	// Constrained viewport enables scrolling and shifts HitTest coordinates.
	small := LayoutPopup(&hdr, items, rootMenuWidthDP, 96, 160)
	if !small.Scrollable || small.MaxScroll() <= 0 {
		t.Fatalf("expected scrollable layout, got %+v", small)
	}
	quitR := small.RowRects[4]
	scrollY := ScrollIntoView(small, 4, 0)
	if scrollY == 0 {
		t.Fatal("ScrollIntoView should scroll down for bottom item")
	}
	clientY := (quitR.Top+quitR.Bottom)/2 - scrollY
	if hit := HitTest(small, items, (quitR.Left+quitR.Right)/2, clientY, scrollY); hit != (HitResult{Row: 4, Button: -1}) {
		t.Fatalf("scrolled quit hit = %+v, want {Row:4 Button:-1}", hit)
	}
}

func TestPositionRootPopupClampsInsideWorkArea(t *testing.T) {
	work := Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1032}
	gap := int32(8)

	// Bottom-right taskbar tray icon: opens above anchor and stays left of right edge.
	bottomRight := Rect{Left: 1850, Top: 1036, Right: 1874, Bottom: 1076}
	pos := PositionRootPopup(bottomRight, 312, 480, work, gap)
	if pos.X+312 > work.Right-gap || pos.X < work.Left+gap {
		t.Fatalf("bottom-right X=%d overflows workArea %+v", pos.X, work)
	}
	if pos.Y+480 > work.Bottom-gap || pos.Y < work.Top+gap {
		t.Fatalf("bottom-right Y=%d overflows workArea %+v", pos.Y, work)
	}

	// Top taskbar anchor: opens below anchor.
	topRight := Rect{Left: 1850, Top: 0, Right: 1874, Bottom: 40}
	topWork := Rect{Left: 0, Top: 40, Right: 1920, Bottom: 1080}
	topPos := PositionRootPopup(topRight, 312, 480, topWork, gap)
	if topPos.Y != topWork.Top+gap {
		t.Fatalf("top taskbar Y=%d, want %d", topPos.Y, topWork.Top+gap)
	}

	// Negative coordinates on a left-side secondary monitor.
	leftWork := Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1040}
	leftAnchor := Rect{Left: -1910, Top: 1044, Right: -1886, Bottom: 1076}
	leftPos := PositionRootPopup(leftAnchor, 312, 480, leftWork, gap)
	if leftPos.X < leftWork.Left+gap || leftPos.X+312 > leftWork.Right-gap {
		t.Fatalf("left-monitor X=%d out of bounds %+v", leftPos.X, leftWork)
	}
}

func TestPositionSubmenuFlipsLeftNearRightEdge(t *testing.T) {
	work := Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1032}
	parentWin := Rect{Left: 1600, Top: 500, Right: 1912, Bottom: 1020}
	parentRow := Rect{Left: 1606, Top: 700, Right: 1906, Bottom: 734}

	pos := PositionSubmenuPopup(parentWin, parentRow, 280, 260, work, 6, 4)
	// No room on the right (1912 + 280 > 1920), so it flips to the left of parentWin.
	if pos.X != parentWin.Left-280+4 {
		t.Fatalf("flipped submenu X=%d, want %d", pos.X, parentWin.Left-280+4)
	}

	// When plenty of room on the right, opens to the right.
	midWin := Rect{Left: 400, Top: 300, Right: 712, Bottom: 820}
	midRow := Rect{Left: 406, Top: 400, Right: 706, Bottom: 434}
	rightPos := PositionSubmenuPopup(midWin, midRow, 280, 260, work, 6, 4)
	if rightPos.X != midWin.Right-4 {
		t.Fatalf("right submenu X=%d, want %d", rightPos.X, midWin.Right-4)
	}
}

func TestKeyboardNavigationSkipsNonFocusableAndTraversesServiceBar(t *testing.T) {
	items := []MenuItem{
		{
			ID:   "service-bar",
			Kind: ItemServiceBar,
			Buttons: []MenuButton{
				{Label: "启动", Enabled: false, Action: ActionStart},
				{Label: "停止", Enabled: true, Action: ActionStop},
				{Label: "重启", Enabled: true, Action: ActionRestart},
			},
		},
		{Kind: ItemSeparator},
		{Kind: ItemSection, Title: "访问"},
		{ID: "disabled", Kind: ItemAction, Title: "禁用", Enabled: false},
		{ID: "open", Kind: ItemAction, Title: "打开", Enabled: true},
		{ID: "quit", Kind: ItemAction, Title: "退出", Enabled: true},
	}

	first := EdgeFocusable(items, true)
	if first != (HitResult{Row: 0, Button: 1}) {
		t.Fatalf("first focusable = %+v, want {Row:0 Button:1}", first)
	}
	if nextBtn := NextButtonInRow(items[0], first.Button, 1); nextBtn != 2 {
		t.Fatalf("NextButtonInRow right = %d, want 2", nextBtn)
	}
	if prevBtn := NextButtonInRow(items[0], first.Button, -1); prevBtn != -1 {
		t.Fatalf("NextButtonInRow left across disabled = %d, want -1", prevBtn)
	}

	next := NextFocusable(items, first.Row, 1)
	if next != (HitResult{Row: 4, Button: -1}) {
		t.Fatalf("next focusable = %+v, want {Row:4 Button:-1}", next)
	}
	last := NextFocusable(items, next.Row, 1)
	if last != (HitResult{Row: 5, Button: -1}) {
		t.Fatalf("last focusable = %+v, want {Row:5 Button:-1}", last)
	}
	wrapped := NextFocusable(items, last.Row, 1)
	if wrapped != (HitResult{Row: 0, Button: 1}) {
		t.Fatalf("wrapped focusable = %+v, want {Row:0 Button:1}", wrapped)
	}
	prev := NextFocusable(items, 0, -1)
	if prev != (HitResult{Row: 5, Button: -1}) {
		t.Fatalf("prev wrap = %+v, want {Row:5 Button:-1}", prev)
	}
}
