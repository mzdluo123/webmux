//go:build windows

package winui

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	popupWindowClass = "WebMuxTrayFluentMenu"
	wsExNoActivate   = 0x08000000

	timerSubmenuOpen  = 1
	timerSubmenuClose = 2
	submenuOpenDelay  = 150
	submenuCloseDelay = 220
)

// menuController manages the stack of native Win32 Fluent popup windows on the
// Win32 UI thread.
type menuController struct {
	instance windows.Handle
	owner    windows.HWND
	palette  FluentPalette
	model    MenuModel
	onAction func(action MenuActionID, arg string)
	logf     func(string, ...any)

	classRegistered bool
	wndProc         uintptr
	cursorArrow     windows.Handle
	cursorHand      windows.Handle

	stack  []*popupWindow
	byHWND map[windows.HWND]*popupWindow
}

type popupWindow struct {
	ctrl       *menuController
	depth      int
	parentID   string // Item.ID in parent popup that opened this submenu
	hwnd       windows.HWND
	dpi        uint32
	workArea   Rect
	fonts      fontSet
	header     *MenuHeader
	items      []MenuItem
	layout     PopupLayout
	hover      HitResult
	pressed    HitResult
	openSub    int
	pendingSub int
	scrollY    int32
	tracking   bool
}

func newMenuController(owner windows.HWND, palette FluentPalette, onAction func(MenuActionID, string), logf func(string, ...any)) *menuController {
	return &menuController{
		instance:    moduleHandle(),
		owner:       owner,
		palette:     palette,
		onAction:    onAction,
		logf:        logf,
		cursorArrow: loadSystemCursor(idcArrow),
		cursorHand:  loadSystemCursor(idcHand),
		byHWND:      make(map[windows.HWND]*popupWindow),
	}
}

func (c *menuController) ensureClass() error {
	if c.classRegistered {
		return nil
	}
	c.wndProc = windows.NewCallback(c.handlePopupMessage)
	className := utf16Ptr(popupWindowClass)
	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		Style:     csDropShadow,
		WndProc:   c.wndProc,
		Instance:  c.instance,
		Cursor:    c.cursorArrow,
		ClassName: className,
	}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		if err != windows.ERROR_CLASS_ALREADY_EXISTS {
			return lastError(r, err)
		}
	}
	c.classRegistered = true
	return nil
}

// Destroy closes any open popups and unregisters the popup window class.
func (c *menuController) Destroy() {
	c.Close()
	if c.classRegistered {
		_, _, _ = procUnregisterClassW.Call(uintptr(unsafe.Pointer(utf16Ptr(popupWindowClass))), uintptr(c.instance))
		c.classRegistered = false
	}
}

// IsOpen reports whether the root popup menu is currently visible.
func (c *menuController) IsOpen() bool {
	return len(c.stack) > 0
}

// Open displays the modern Fluent root popup anchored at anchor (in screen coordinates).
func (c *menuController) Open(anchor Rect, model MenuModel, palette FluentPalette) {
	c.Close()
	c.model = model
	c.palette = palette
	if err := c.ensureClass(); err != nil {
		if c.logf != nil {
			c.logf("register tray popup class failed: %v", err)
		}
		return
	}

	center := Point{X: (anchor.Left + anchor.Right) / 2, Y: (anchor.Top + anchor.Bottom) / 2}
	work, dpi := monitorInfoAt(center)
	gap := scaleDP(menuTaskbarGapDP, dpi)
	maxH := work.Height() - gap*2
	if maxH < scaleDP(200, dpi) {
		maxH = work.Height()
	}

	hdr := model.Header
	layout := LayoutPopup(&hdr, model.Items, rootMenuWidthDP, dpi, maxH)
	pos := PositionRootPopup(anchor, layout.Width, layout.ViewportHeight, work, gap)

	pw, err := c.createPopup(0, "", &hdr, model.Items, layout, pos, work, dpi, false)
	if err != nil {
		if c.logf != nil {
			c.logf("create tray popup failed: %v", err)
		}
		return
	}
	c.stack = []*popupWindow{pw}
	_, _, _ = procShowWindow.Call(uintptr(pw.hwnd), swShow)
	_, _, _ = procSetForegroundWindow.Call(uintptr(pw.hwnd))
	_, _, _ = procSetFocus.Call(uintptr(pw.hwnd))
	_, _, _ = procUpdateWindow.Call(uintptr(pw.hwnd))
}

// Close dismisses the entire popup menu stack and frees GDI resources.
func (c *menuController) Close() {
	for i := len(c.stack) - 1; i >= 0; i-- {
		c.destroyPopup(c.stack[i])
	}
	c.stack = nil
}

// UpdateTheme applies a new light/dark palette immediately to any open popups.
func (c *menuController) UpdateTheme(palette FluentPalette) {
	c.palette = palette
	for _, pw := range c.stack {
		applyPopupDWM(pw.hwnd, palette)
		pw.invalidate()
	}
}

// UpdateModel refreshes open popups in place when tray state updates while the
// menu is visible.
func (c *menuController) UpdateModel(model MenuModel) {
	c.model = model
	if len(c.stack) == 0 {
		return
	}
	root := c.stack[0]
	hdr := model.Header
	root.updateContent(&hdr, model.Items, rootMenuWidthDP)

	for depth := 1; depth < len(c.stack); depth++ {
		parent := c.stack[depth-1]
		child := c.stack[depth]
		idx := findItemIndexByID(parent.items, child.parentID)
		if idx < 0 || parent.items[idx].Kind != ItemSubmenu || !parent.items[idx].Enabled || len(parent.items[idx].Children) == 0 {
			c.closeFromDepth(depth)
			break
		}
		parent.openSub = idx
		child.updateContent(nil, parent.items[idx].Children, 0)
	}
}

func findItemIndexByID(items []MenuItem, id string) int {
	if id == "" {
		return -1
	}
	for i, it := range items {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func (c *menuController) createPopup(depth int, parentID string, header *MenuHeader, items []MenuItem, layout PopupLayout, pos Point, work Rect, dpi uint32, noActivate bool) (*popupWindow, error) {
	exStyle := uint32(wsExTopmost | wsExToolWindow)
	if noActivate {
		exStyle |= wsExNoActivate
	}
	style := uint32(wsPopup | wsClipSiblings | wsClipChildren)
	hwndRaw, _, err := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(utf16Ptr(popupWindowClass))),
		0,
		uintptr(style),
		uintptr(pos.X),
		uintptr(pos.Y),
		uintptr(layout.Width),
		uintptr(layout.ViewportHeight),
		uintptr(c.owner),
		0,
		uintptr(c.instance),
		0,
	)
	if hwndRaw == 0 {
		return nil, lastError(hwndRaw, err)
	}
	hwnd := windows.HWND(hwndRaw)
	if actualDPI := windowDPI(hwnd); actualDPI != dpi && actualDPI >= 96 {
		dpi = actualDPI
	}
	pw := &popupWindow{
		ctrl:       c,
		depth:      depth,
		parentID:   parentID,
		hwnd:       hwnd,
		dpi:        dpi,
		workArea:   work,
		fonts:      newFontSet(dpi),
		header:     header,
		items:      items,
		layout:     layout,
		hover:      hitNone,
		pressed:    hitNone,
		openSub:    -1,
		pendingSub: -1,
	}
	c.byHWND[hwnd] = pw
	applyPopupDWM(hwnd, c.palette)
	return pw, nil
}

func (c *menuController) destroyPopup(pw *popupWindow) {
	if pw == nil {
		return
	}
	if pw.hwnd != 0 {
		_, _, _ = procKillTimer.Call(uintptr(pw.hwnd), timerSubmenuOpen)
		_, _, _ = procKillTimer.Call(uintptr(pw.hwnd), timerSubmenuClose)
		delete(c.byHWND, pw.hwnd)
		hwnd := pw.hwnd
		pw.hwnd = 0
		_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
	}
	pw.fonts.Destroy()
}

func (c *menuController) closeFromDepth(depth int) {
	if depth < 0 {
		depth = 0
	}
	for i := len(c.stack) - 1; i >= depth; i-- {
		c.destroyPopup(c.stack[i])
	}
	if depth < len(c.stack) {
		c.stack = c.stack[:depth]
	}
	if depth > 0 && depth-1 < len(c.stack) {
		parent := c.stack[depth-1]
		if parent.openSub != -1 {
			parent.openSub = -1
			parent.invalidate()
		}
	}
}

func (c *menuController) openSubmenu(parent *popupWindow, rowIdx int, focusFirst bool) {
	if parent == nil || rowIdx < 0 || rowIdx >= len(parent.items) {
		return
	}
	it := parent.items[rowIdx]
	if it.Kind != ItemSubmenu || !it.Enabled || len(it.Children) == 0 {
		return
	}
	if parent.openSub == rowIdx && parent.depth+1 < len(c.stack) {
		if focusFirst {
			sub := c.stack[parent.depth+1]
			sub.hover = EdgeFocusable(sub.items, true)
			sub.invalidate()
		}
		return
	}

	c.closeFromDepth(parent.depth + 1)

	parentWin := getWindowRect(parent.hwnd)
	rowRect := offsetRectY(parent.layout.RowRects[rowIdx], -parent.scrollY)
	rowScreen := Rect{
		Left:   parentWin.Left + rowRect.Left,
		Top:    parentWin.Top + rowRect.Top,
		Right:  parentWin.Left + rowRect.Right,
		Bottom: parentWin.Top + rowRect.Bottom,
	}

	gap := scaleDP(menuTaskbarGapDP, parent.dpi)
	maxH := parent.workArea.Height() - gap*2
	if maxH < scaleDP(160, parent.dpi) {
		maxH = parent.workArea.Height()
	}

	subLayout := LayoutPopup(nil, it.Children, 0, parent.dpi, maxH)
	pos := PositionSubmenuPopup(
		parentWin,
		rowScreen,
		subLayout.Width,
		subLayout.ViewportHeight,
		parent.workArea,
		subLayout.Padding,
		scaleDP(menuSubmenuOverlap, parent.dpi),
	)

	child, err := c.createPopup(parent.depth+1, it.ID, nil, it.Children, subLayout, pos, parent.workArea, parent.dpi, true)
	if err != nil {
		return
	}
	if focusFirst {
		child.hover = EdgeFocusable(child.items, true)
	}
	parent.openSub = rowIdx
	parent.invalidate()
	c.stack = append(c.stack, child)
	_, _, _ = procSetWindowPos.Call(
		uintptr(child.hwnd),
		hwndTopmost,
		uintptr(pos.X),
		uintptr(pos.Y),
		uintptr(subLayout.Width),
		uintptr(subLayout.ViewportHeight),
		swpNoActivate|swpShowWindow,
	)
	_, _, _ = procUpdateWindow.Call(uintptr(child.hwnd))
}
