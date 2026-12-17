//go:build windows

package winui

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func (c *menuController) activateHit(pw *popupWindow, hit HitResult) {
	if pw == nil || hit.Row < 0 || hit.Row >= len(pw.items) {
		return
	}
	it := pw.items[hit.Row]
	switch it.Kind {
	case ItemSubmenu:
		if it.Enabled {
			c.openSubmenu(pw, hit.Row, true)
		}
	case ItemServiceBar:
		if hit.Button >= 0 && hit.Button < len(it.Buttons) {
			btn := it.Buttons[hit.Button]
			if btn.Enabled && btn.Action != ActionNone {
				c.Close()
				if c.onAction != nil {
					c.onAction(btn.Action, "")
				}
			}
		}
	default:
		if it.Enabled && it.Action != ActionNone {
			action, arg := it.Action, it.Arg
			c.Close()
			if c.onAction != nil {
				c.onAction(action, arg)
			}
		}
	}
}

func (c *menuController) activePopup() *popupWindow {
	if len(c.stack) == 0 {
		return nil
	}
	return c.stack[len(c.stack)-1]
}

func (c *menuController) handleKeyDown(vk uint32) {
	pw := c.activePopup()
	if pw == nil {
		return
	}
	switch vk {
	case vkEscape:
		if pw.depth > 0 {
			c.closeFromDepth(pw.depth)
		} else {
			c.Close()
		}
	case vkDown:
		pw.hover = NextFocusable(pw.items, pw.hover.Row, 1)
		pw.scrollY = ScrollIntoView(pw.layout, pw.hover.Row, pw.scrollY)
		pw.invalidate()
	case vkUp:
		pw.hover = NextFocusable(pw.items, pw.hover.Row, -1)
		pw.scrollY = ScrollIntoView(pw.layout, pw.hover.Row, pw.scrollY)
		pw.invalidate()
	case vkHome:
		pw.hover = EdgeFocusable(pw.items, true)
		pw.scrollY = ScrollIntoView(pw.layout, pw.hover.Row, pw.scrollY)
		pw.invalidate()
	case vkEnd:
		pw.hover = EdgeFocusable(pw.items, false)
		pw.scrollY = ScrollIntoView(pw.layout, pw.hover.Row, pw.scrollY)
		pw.invalidate()
	case vkRight:
		if pw.hover.Row >= 0 && pw.hover.Row < len(pw.items) {
			it := pw.items[pw.hover.Row]
			if it.Kind == ItemServiceBar {
				if next := NextButtonInRow(it, pw.hover.Button, 1); next >= 0 {
					pw.hover.Button = next
					pw.invalidate()
				}
				return
			}
			if it.Kind == ItemSubmenu && it.Enabled {
				c.openSubmenu(pw, pw.hover.Row, true)
			}
		}
	case vkLeft:
		if pw.hover.Row >= 0 && pw.hover.Row < len(pw.items) && pw.items[pw.hover.Row].Kind == ItemServiceBar {
			if prev := NextButtonInRow(pw.items[pw.hover.Row], pw.hover.Button, -1); prev >= 0 {
				pw.hover.Button = prev
				pw.invalidate()
				return
			}
		}
		if pw.depth > 0 {
			c.closeFromDepth(pw.depth)
		}
	case vkReturn, vkSpace:
		c.activateHit(pw, pw.hover)
	}
}

func (c *menuController) handlePopupMessage(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	pw := c.byHWND[hwnd]
	if pw == nil {
		r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			paintPopup(hdc, paintContext{
				palette: c.palette,
				fonts:   &pw.fonts,
				layout:  pw.layout,
				header:  pw.header,
				items:   pw.items,
				hover:   pw.hover,
				pressed: pw.pressed,
				openSub: pw.openSub,
				scrollY: pw.scrollY,
			})
			_, _, _ = procEndPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
		}
		return 0

	case wmActivate:
		if (wParam & 0xffff) == waInactive {
			other := windows.HWND(lParam)
			if _, owned := c.byHWND[other]; !owned {
				c.Close()
			}
		}
		return 0

	case wmKeyDown:
		c.handleKeyDown(uint32(wParam))
		return 0

	case wmSetCursor:
		cur := c.cursorArrow
		if pw.hover.Row >= 0 {
			cur = c.cursorHand
		}
		_, _, _ = procSetCursor.Call(uintptr(cur))
		return 1

	case wmMouseMove:
		if !pw.tracking {
			tme := trackMouseEventStruct{
				Size:      uint32(unsafe.Sizeof(trackMouseEventStruct{})),
				Flags:     tmeLeave,
				HwndTrack: hwnd,
			}
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			pw.tracking = true
		}
		for i := 0; i < pw.depth && i < len(c.stack); i++ {
			_, _, _ = procKillTimer.Call(uintptr(c.stack[i].hwnd), timerSubmenuClose)
		}
		x := signedLoWord(lParam)
		y := signedHiWord(lParam)
		hit := HitTest(pw.layout, pw.items, x, y, pw.scrollY)
		if hit != pw.hover {
			pw.hover = hit
			pw.invalidate()
			pw.scheduleSubmenuHover(hit)
		}
		return 0

	case wmMouseLeave:
		pw.tracking = false
		_, _, _ = procKillTimer.Call(uintptr(hwnd), timerSubmenuOpen)
		if pw.hover != hitNone {
			pw.hover = hitNone
			pw.invalidate()
		}
		return 0

	case wmTimer:
		switch wParam {
		case timerSubmenuOpen:
			_, _, _ = procKillTimer.Call(uintptr(hwnd), timerSubmenuOpen)
			if pw.pendingSub >= 0 && pw.hover.Row == pw.pendingSub {
				c.openSubmenu(pw, pw.pendingSub, false)
			}
		case timerSubmenuClose:
			_, _, _ = procKillTimer.Call(uintptr(hwnd), timerSubmenuClose)
			if pw.hover.Row != pw.openSub {
				c.closeFromDepth(pw.depth + 1)
			}
		}
		return 0

	case wmLButtonDown:
		x := signedLoWord(lParam)
		y := signedHiWord(lParam)
		pw.pressed = HitTest(pw.layout, pw.items, x, y, pw.scrollY)
		pw.invalidate()
		return 0

	case wmLButtonUp:
		x := signedLoWord(lParam)
		y := signedHiWord(lParam)
		hit := HitTest(pw.layout, pw.items, x, y, pw.scrollY)
		pressed := pw.pressed
		pw.pressed = hitNone
		pw.invalidate()
		if hit.Row >= 0 && hit == pressed {
			c.activateHit(pw, hit)
		}
		return 0

	case wmMouseWheel:
		if pw.layout.Scrollable {
			delta := wheelDelta(wParam)
			step := scaleDP(36, pw.dpi)
			next := pw.layout.ClampScroll(pw.scrollY - (delta*step)/120)
			if next != pw.scrollY {
				pw.scrollY = next
				pw.pressed = hitNone
				cur := getCursorPoint()
				wr := getWindowRect(hwnd)
				pw.hover = HitTest(pw.layout, pw.items, cur.X-wr.Left, cur.Y-wr.Top, pw.scrollY)
				pw.invalidate()
			}
		}
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

func (pw *popupWindow) scheduleSubmenuHover(hit HitResult) {
	_, _, _ = procKillTimer.Call(uintptr(pw.hwnd), timerSubmenuOpen)
	_, _, _ = procKillTimer.Call(uintptr(pw.hwnd), timerSubmenuClose)

	if hit.Row >= 0 && hit.Row < len(pw.items) && pw.items[hit.Row].Kind == ItemSubmenu && pw.items[hit.Row].Enabled {
		if pw.openSub == hit.Row {
			return
		}
		pw.pendingSub = hit.Row
		_, _, _ = procSetTimer.Call(uintptr(pw.hwnd), timerSubmenuOpen, submenuOpenDelay, 0)
		return
	}
	pw.pendingSub = -1
	if pw.openSub >= 0 {
		_, _, _ = procSetTimer.Call(uintptr(pw.hwnd), timerSubmenuClose, submenuCloseDelay, 0)
	}
}

func (pw *popupWindow) updateContent(header *MenuHeader, items []MenuItem, widthDP int) {
	gap := scaleDP(menuTaskbarGapDP, pw.dpi)
	maxH := pw.workArea.Height() - gap*2
	if maxH < scaleDP(160, pw.dpi) {
		maxH = pw.workArea.Height()
	}
	nextLayout := LayoutPopup(header, items, widthDP, pw.dpi, maxH)
	pw.header = header
	pw.items = items
	oldW, oldH := pw.layout.Width, pw.layout.ViewportHeight
	pw.layout = nextLayout
	pw.scrollY = nextLayout.ClampScroll(pw.scrollY)
	if pw.hover.Row >= len(items) {
		pw.hover = hitNone
	}
	if oldW != nextLayout.Width || oldH != nextLayout.ViewportHeight {
		cur := getWindowRect(pw.hwnd)
		newY := cur.Top
		if cur.Bottom > (pw.workArea.Top+pw.workArea.Bottom)/2 {
			newY = cur.Bottom - nextLayout.ViewportHeight
		}
		if newY < pw.workArea.Top+gap {
			newY = pw.workArea.Top + gap
		}
		if newY+nextLayout.ViewportHeight > pw.workArea.Bottom-gap {
			newY = pw.workArea.Bottom - gap - nextLayout.ViewportHeight
		}
		newX := cur.Left
		if newX+nextLayout.Width > pw.workArea.Right-gap {
			newX = pw.workArea.Right - gap - nextLayout.Width
		}
		if newX < pw.workArea.Left+gap {
			newX = pw.workArea.Left + gap
		}
		_, _, _ = procMoveWindow.Call(uintptr(pw.hwnd), uintptr(newX), uintptr(newY), uintptr(nextLayout.Width), uintptr(nextLayout.ViewportHeight), 1)
	}
	pw.invalidate()
}

func (pw *popupWindow) invalidate() {
	if pw.hwnd != 0 {
		_, _, _ = procInvalidateRect.Call(uintptr(pw.hwnd), 0, 0)
	}
}
