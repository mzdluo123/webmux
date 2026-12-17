//go:build windows

package winui

import (
	"bytes"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const trayHostClass = "WebMuxTrayHostWindow"

type trayHostCallbacks struct {
	OnReady       func()
	OnExit        func()
	OnLeftClick   func()
	OnContextMenu func(anchor Rect)
	OnThemeChange func()
	Logf          func(string, ...any)
}

// trayHost owns the hidden Win32 message window, Shell_NotifyIconW icon, GDI+
// token and main UI message loop. All UI mutations are marshaled onto the
// message-loop thread via Invoke.
type trayHost struct {
	cb trayHostCallbacks

	instance         windows.Handle
	wmTaskbarCreated uint32
	gdipToken        uintptr

	hwndVal atomic.Uintptr
	closed  atomic.Bool

	// UI-thread state (only read/written on the message-loop thread).
	iconAdded   bool
	currentICO  []byte
	currentIcon windows.Handle
	currentTip  string

	invokeMu sync.Mutex
	pending  []func()

	// Kept alive as a field so the callback stays rooted for the process lifetime.
	wndProc uintptr
}

var (
	activeHostMu sync.Mutex
	activeHost   *trayHost
)

func newTrayHost(cb trayHostCallbacks) *trayHost {
	return &trayHost{cb: cb}
}

func (h *trayHost) HWND() windows.HWND {
	return windows.HWND(h.hwndVal.Load())
}

// Run runs the Win32 message loop until Quit or Windows session end. It must
// be called on the main goroutine.
func (h *trayHost) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	enableDPIAwareness()
	enableUXThemeDarkMode()

	if err := h.startGDIPlus(); err != nil {
		h.logf("gdiplus startup failed: %v", err)
	}
	defer h.stopGDIPlus()

	h.instance = moduleHandle()
	msgID, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr("TaskbarCreated"))))
	h.wmTaskbarCreated = uint32(msgID)

	h.wndProc = windows.NewCallback(h.handleMessage)
	className := utf16Ptr(trayHostClass)
	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   h.wndProc,
		Instance:  h.instance,
		ClassName: className,
	}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		// Ignore ERROR_CLASS_ALREADY_EXISTS in tests that create multiple hosts.
		if err != windows.ERROR_CLASS_ALREADY_EXISTS {
			return lastError(r, err)
		}
	}
	defer func() {
		_, _, _ = procUnregisterClassW.Call(uintptr(unsafe.Pointer(className)), uintptr(h.instance))
	}()

	activeHostMu.Lock()
	activeHost = h
	activeHostMu.Unlock()
	defer func() {
		activeHostMu.Lock()
		if activeHost == h {
			activeHost = nil
		}
		activeHostMu.Unlock()
	}()

	hwndRaw, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr("WebMux Tray"))),
		0,
		0, 0, 0, 0,
		0, 0, uintptr(h.instance), 0,
	)
	if hwndRaw == 0 {
		return lastError(hwndRaw, err)
	}
	h.hwndVal.Store(hwndRaw)

	if h.cb.OnReady != nil {
		h.cb.OnReady()
	}

	var msg winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		ret := int32(r)
		if ret <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	h.removeIcon()
	h.destroyCurrentIcon()
	if cur := h.HWND(); cur != 0 {
		h.hwndVal.Store(0)
		_, _, _ = procDestroyWindow.Call(uintptr(cur))
	}
	if h.cb.OnExit != nil {
		h.cb.OnExit()
	}
	return nil
}

// Invoke schedules fn to run on the Win32 UI thread.
func (h *trayHost) Invoke(fn func()) {
	if fn == nil || h.closed.Load() {
		return
	}
	h.invokeMu.Lock()
	h.pending = append(h.pending, fn)
	h.invokeMu.Unlock()
	if hwnd := h.HWND(); hwnd != 0 {
		_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmTrayInvoke, 0, 0)
	}
}

func (h *trayHost) drainInvokes() {
	for {
		h.invokeMu.Lock()
		if len(h.pending) == 0 {
			h.invokeMu.Unlock()
			return
		}
		batch := h.pending
		h.pending = nil
		h.invokeMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

// SetIcon updates the notification area icon from raw .ico bytes.
func (h *trayHost) SetIcon(ico []byte) {
	if len(ico) == 0 {
		return
	}
	copied := append([]byte(nil), ico...)
	h.Invoke(func() {
		if bytes.Equal(copied, h.currentICO) && h.iconAdded {
			return
		}
		h.applyIconOnUI(copied)
	})
}

// SetTooltip updates the hover tooltip text (truncated to Windows' 127 UTF-16
// code units limit).
func (h *trayHost) SetTooltip(tip string) {
	h.Invoke(func() {
		if tip == h.currentTip && h.iconAdded {
			return
		}
		h.currentTip = tip
		h.syncNotifyIcon(nifTip)
	})
}

// Quit stops the Win32 message loop cleanly from any goroutine.
func (h *trayHost) Quit() {
	if h.closed.Swap(true) {
		return
	}
	hwnd := h.HWND()
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
	}
}

func (h *trayHost) applyIconOnUI(ico []byte) {
	size := int(h.smallIconSize())
	icon := createIconFromICO(ico, size)
	if icon == 0 {
		h.logf("failed to decode tray icon (%d bytes)", len(ico))
		return
	}
	old := h.currentIcon
	h.currentICO = ico
	h.currentIcon = icon
	h.syncNotifyIcon(nifIcon)
	if old != 0 {
		_, _, _ = procDestroyIcon.Call(uintptr(old))
	}
}

func (h *trayHost) smallIconSize() int32 {
	r, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if int32(r) >= 16 {
		return int32(r)
	}
	return 16
}

func (h *trayHost) syncNotifyIcon(extraFlags uint32) {
	hwnd := h.HWND()
	if hwnd == 0 {
		return
	}
	nid := notifyIconData{
		Wnd:             hwnd,
		ID:              trayIconID,
		CallbackMessage: wmTrayCallback,
		Icon:            h.currentIcon,
	}
	nid.Size = uint32(unsafe.Sizeof(nid))
	copyUTF16(nid.Tip[:], h.currentTip)

	if !h.iconAdded {
		nid.Flags = nifMsg | nifTip
		if h.currentIcon != 0 {
			nid.Flags |= nifIcon
		}
		if r, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r != 0 {
			h.iconAdded = true
		} else {
			h.logf("Shell_NotifyIcon(NIM_ADD) failed: %v", err)
		}
		return
	}
	nid.Flags = extraFlags
	if r, _, err := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid))); r == 0 {
		// Explorer may have restarted; attempt to re-add the icon once.
		nid.Flags = nifMsg | nifTip
		if h.currentIcon != 0 {
			nid.Flags |= nifIcon
		}
		if r2, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r2 == 0 {
			h.logf("Shell_NotifyIcon(NIM_MODIFY) failed: %v", err)
		}
	}
}

func (h *trayHost) removeIcon() {
	if !h.iconAdded {
		return
	}
	hwnd := h.HWND()
	if hwnd == 0 {
		return
	}
	nid := notifyIconData{Wnd: hwnd, ID: trayIconID}
	nid.Size = uint32(unsafe.Sizeof(nid))
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	h.iconAdded = false
}

func (h *trayHost) destroyCurrentIcon() {
	if h.currentIcon != 0 {
		_, _, _ = procDestroyIcon.Call(uintptr(h.currentIcon))
		h.currentIcon = 0
	}
}

func (h *trayHost) startGDIPlus() error {
	if procGdiplusStartup.Find() != nil {
		return nil
	}
	in := gdiplusStartupInput{GdiplusVersion: 1}
	var token uintptr
	st, _, _ := procGdiplusStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
	if st != 0 {
		return syscall.EINVAL
	}
	h.gdipToken = token
	return nil
}

func (h *trayHost) stopGDIPlus() {
	if h.gdipToken != 0 && procGdiplusShutdown.Find() == nil {
		_, _, _ = procGdiplusShutdown.Call(h.gdipToken)
		h.gdipToken = 0
	}
}

func (h *trayHost) handleMessage(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	if h.wmTaskbarCreated != 0 && msg == h.wmTaskbarCreated {
		h.iconAdded = false
		h.syncNotifyIcon(nifIcon | nifTip)
		return 0
	}
	switch msg {
	case wmTrayInvoke:
		h.drainInvokes()
		return 0
	case wmTrayCallback:
		switch uint32(lParam & 0xffff) {
		case wmLButtonUp:
			if h.cb.OnLeftClick != nil {
				h.cb.OnLeftClick()
			}
		case wmRButtonUp, wmContextMenu:
			if h.cb.OnContextMenu != nil {
				anchor, ok := trayIconRect(hwnd)
				if !ok {
					pt := getCursorPoint()
					anchor = Rect{Left: pt.X, Top: pt.Y, Right: pt.X + 1, Bottom: pt.Y + 1}
				}
				h.cb.OnContextMenu(anchor)
			}
		}
		return 0
	case wmSettingChange:
		flushUXThemeMenus()
		if h.cb.OnThemeChange != nil {
			h.cb.OnThemeChange()
		}
		return 0
	case wmQueryEndSession:
		return 1
	case wmEndSession:
		if wParam != 0 {
			h.removeIcon()
			if h.cb.OnExit != nil {
				h.cb.OnExit()
			}
		}
		return 0
	case wmClose:
		h.removeIcon()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	case wmDestroy:
		h.removeIcon()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

func (h *trayHost) logf(format string, args ...any) {
	if h.cb.Logf != nil {
		h.cb.Logf(format, args...)
	}
}
