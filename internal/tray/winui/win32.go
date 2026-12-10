//go:build windows

package winui

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	uxtheme  = windows.NewLazySystemDLL("uxtheme.dll")
	gdiplus  = windows.NewLazySystemDLL("gdiplus.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procUnregisterClassW              = user32.NewProc("UnregisterClassW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW        = user32.NewProc("RegisterWindowMessageW")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procMoveWindow                    = user32.NewProc("MoveWindow")
	procGetWindowRect                 = user32.NewProc("GetWindowRect")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procSetFocus                      = user32.NewProc("SetFocus")
	procInvalidateRect                = user32.NewProc("InvalidateRect")
	procUpdateWindow                  = user32.NewProc("UpdateWindow")
	procBeginPaint                    = user32.NewProc("BeginPaint")
	procEndPaint                      = user32.NewProc("EndPaint")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procSetCursor                     = user32.NewProc("SetCursor")
	procTrackMouseEvent               = user32.NewProc("TrackMouseEvent")
	procSetTimer                      = user32.NewProc("SetTimer")
	procKillTimer                     = user32.NewProc("KillTimer")
	procMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procCreateIconFromResourceEx      = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon                   = user32.NewProc("DestroyIcon")
	procDrawTextW                     = user32.NewProc("DrawTextW")
	procOpenClipboard                 = user32.NewProc("OpenClipboard")
	procCloseClipboard                = user32.NewProc("CloseClipboard")
	procEmptyClipboard                = user32.NewProc("EmptyClipboard")
	procSetClipboardData              = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW      = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardSequenceNumber    = user32.NewProc("GetClipboardSequenceNumber")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")

	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	procShellNotifyIconGetRect = shell32.NewProc("Shell_NotifyIconGetRect")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procGetDIBits          = gdi32.NewProc("GetDIBits")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procBitBlt             = gdi32.NewProc("BitBlt")
	procCreateFontIndirect = gdi32.NewProc("CreateFontIndirectW")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")

	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")

	procSetProcessDpiAwareness = shcore.NewProc("SetProcessDpiAwareness")
	procGetDpiForMonitor       = shcore.NewProc("GetDpiForMonitor")

	procGdiplusStartup      = gdiplus.NewProc("GdiplusStartup")
	procGdiplusShutdown     = gdiplus.NewProc("GdiplusShutdown")
	procGdipCreateFromHDC   = gdiplus.NewProc("GdipCreateFromHDC")
	procGdipDeleteGraphics  = gdiplus.NewProc("GdipDeleteGraphics")
	procGdipSetSmoothing    = gdiplus.NewProc("GdipSetSmoothingMode")
	procGdipSetPixelOffset  = gdiplus.NewProc("GdipSetPixelOffsetMode")
	procGdipCreateSolidFill = gdiplus.NewProc("GdipCreateSolidFill")
	procGdipDeleteBrush     = gdiplus.NewProc("GdipDeleteBrush")
	procGdipCreatePath      = gdiplus.NewProc("GdipCreatePath")
	procGdipDeletePath      = gdiplus.NewProc("GdipDeletePath")
	procGdipStartPathFigure = gdiplus.NewProc("GdipStartPathFigure")
	procGdipClosePathFigure = gdiplus.NewProc("GdipClosePathFigure")
	procGdipAddPathBeziers  = gdiplus.NewProc("GdipAddPathBeziers")
	procGdipAddPathPolygon  = gdiplus.NewProc("GdipAddPathPolygon")
	procGdipFillPath        = gdiplus.NewProc("GdipFillPath")
	procGdipFillEllipseI    = gdiplus.NewProc("GdipFillEllipseI")
	procGdipFillRectangleI  = gdiplus.NewProc("GdipFillRectangleI")
)

const (
	wmDestroy         = 0x0002
	wmActivate        = 0x0006
	wmPaint           = 0x000f
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEraseBkgnd      = 0x0014
	wmEndSession      = 0x0016
	wmSettingChange   = 0x001a
	wmSetCursor       = 0x0020
	wmContextMenu     = 0x007b
	wmKeyDown         = 0x0100
	wmTimer           = 0x0113
	wmMouseMove       = 0x0200
	wmLButtonDown     = 0x0201
	wmLButtonUp       = 0x0202
	wmRButtonUp       = 0x0205
	wmMouseWheel      = 0x020a
	wmMouseLeave      = 0x02a3
	wmApp             = 0x8000

	trayIconID     = 100
	wmTrayCallback = wmApp + 1
	wmTrayInvoke   = wmApp + 2

	wsPopup          = 0x80000000
	wsClipSiblings   = 0x04000000
	wsClipChildren   = 0x02000000
	wsExTopmost      = 0x00000008
	wsExToolWindow   = 0x00000080
	csDropShadow     = 0x00020000
	swShow           = 5
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	hwndTopmost      = ^uintptr(0) // (HWND)-1
	waInactive       = 0
	tmeLeave         = 0x00000002
	idcArrow         = 32512
	idcHand          = 32649
	smCxSmIcon       = 49
	monitorToNearest = 2
	mdtEffectiveDPI  = 0

	vkReturn = 0x0d
	vkEscape = 0x1b
	vkSpace  = 0x20
	vkEnd    = 0x23
	vkHome   = 0x24
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002
	nifMsg    = 0x00000001
	nifIcon   = 0x00000002
	nifTip    = 0x00000004
	nifInfo   = 0x00000010
	niifInfo  = 0x00000001

	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaWindowCornerPreference  = 33
	dwmwaBorderColor             = 34
	dwmwcpRound                  = 2

	dtLeft        = 0x00000000
	dtRight       = 0x00000002
	dtVCenter     = 0x00000004
	dtSingleLine  = 0x00000020
	dtNoPrefix    = 0x00000800
	dtEndEllipsis = 0x00008000

	bkTransparent    = 1
	srcCopy          = 0x00cc0020
	biRGB            = 0
	dibRGBColors     = 0
	cleartypeQuality = 5
	defaultCharSet   = 1
	fwRegular        = 400
	fwSemiBold       = 600
	lrDefaultColor   = 0x0000

	smoothingModeAntiAlias = 4
	pixelOffsetModeHigh    = 2
	fillModeAlternate      = 0
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type winMsg struct {
	Hwnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      Point
}

type paintStruct struct {
	HDC       uintptr
	Erase     int32
	Paint     Rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type monitorInfo struct {
	Size    uint32
	Monitor Rect
	Work    Rect
	Flags   uint32
}

type trackMouseEventStruct struct {
	Size      uint32
	Flags     uint32
	HwndTrack windows.HWND
	HoverTime uint32
}

type logFontW struct {
	Height         int32
	Width          int32
	Escapement     int32
	Orientation    int32
	Weight         int32
	Italic         byte
	Underline      byte
	StrikeOut      byte
	CharSet        byte
	OutPrecision   byte
	ClipPrecision  byte
	Quality        byte
	PitchAndFamily byte
	FaceName       [32]uint16
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type notifyIconIdentifier struct {
	Size     uint32
	Wnd      windows.HWND
	ID       uint32
	GUIDItem windows.GUID
}

type gdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

type gpPointF struct {
	X, Y float32
}

func enableDPIAwareness() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	if procSetProcessDpiAwarenessContext.Find() == nil {
		if r, _, _ := procSetProcessDpiAwarenessContext.Call(^uintptr(3)); r != 0 {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		const processPerMonitorDPIAware = 2
		_, _, _ = procSetProcessDpiAwareness.Call(processPerMonitorDPIAware)
		return
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

// enableUXThemeDarkMode tells Windows 10 1903+ / Windows 11 that this process
// supports dark-mode native chrome (scrollbars, standard dialogs, menus).
func enableUXThemeDarkMode() {
	if err := uxtheme.Load(); err != nil {
		return
	}
	// Ordinal 135: SetPreferredAppMode(AllowDark = 1)
	if proc, err := windows.GetProcAddressByOrdinal(windows.Handle(uxtheme.Handle()), 135); err == nil && proc != 0 {
		_, _, _ = syscall.SyscallN(proc, 1)
	}
	flushUXThemeMenus()
}

func flushUXThemeMenus() {
	if err := uxtheme.Load(); err != nil {
		return
	}
	// Ordinal 136: FlushMenuThemes()
	if proc, err := windows.GetProcAddressByOrdinal(windows.Handle(uxtheme.Handle()), 136); err == nil && proc != 0 {
		_, _, _ = syscall.SyscallN(proc)
	}
}

func applyPopupDWM(hwnd windows.HWND, palette FluentPalette) {
	if procDwmSetWindowAttribute.Find() != nil {
		return
	}
	var dark int32
	if palette.Dark {
		dark = 1
	}
	r, _, _ := procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))
	if r != 0 {
		_, _, _ = procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaUseImmersiveDarkModeOld, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))
	}
	corner := uint32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))
	border := rgbToCOLORREF(palette.Border)
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), unsafe.Sizeof(border))
}

func monitorInfoAt(pt Point) (work Rect, dpi uint32) {
	// MonitorFromPoint passes POINT by value packed in one 64-bit register on
	// 64-bit Windows: low 32 bits = X, high 32 bits = Y.
	packed := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
	hmon, _, _ := procMonitorFromPoint.Call(packed, monitorToNearest)
	dpi = 96
	work = Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
	if hmon == 0 {
		return work, dpi
	}
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if r, _, _ := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); r != 0 {
		work = mi.Work
	}
	if procGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if r, _, _ := procGetDpiForMonitor.Call(hmon, mdtEffectiveDPI, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx >= 96 {
			dpi = dx
		}
	}
	return work, dpi
}

func windowDPI(hwnd windows.HWND) uint32 {
	if procGetDpiForWindow.Find() == nil && hwnd != 0 {
		if r, _, _ := procGetDpiForWindow.Call(uintptr(hwnd)); r >= 96 {
			return uint32(r)
		}
	}
	return 96
}

func getCursorPoint() Point {
	var pt Point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return pt
}

func getWindowRect(hwnd windows.HWND) Rect {
	var r Rect
	_, _, _ = procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r)))
	return r
}

func trayIconRect(hwnd windows.HWND) (Rect, bool) {
	if procShellNotifyIconGetRect.Find() != nil || hwnd == 0 {
		return Rect{}, false
	}
	ident := notifyIconIdentifier{
		Size: uint32(unsafe.Sizeof(notifyIconIdentifier{})),
		Wnd:  hwnd,
		ID:   trayIconID,
	}
	var rect Rect
	hr, _, _ := procShellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&ident)), uintptr(unsafe.Pointer(&rect)))
	if hr != 0 || rect.Width() <= 0 || rect.Height() <= 0 {
		return Rect{}, false
	}
	return rect, true
}

func createIconFromICO(ico []byte, size int) windows.Handle {
	img, ok := selectIconResource(ico, size)
	if !ok || len(img) == 0 {
		return 0
	}
	const iconVersion = 0x00030000
	h, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&img[0])),
		uintptr(len(img)),
		1, // fIcon = TRUE
		iconVersion,
		uintptr(int32(size)),
		uintptr(int32(size)),
		lrDefaultColor,
	)
	return windows.Handle(h)
}

func moduleHandle() windows.Handle {
	h, _, _ := procGetModuleHandleW.Call(0)
	return windows.Handle(h)
}

func loadSystemCursor(id uintptr) windows.Handle {
	h, _, _ := procLoadCursorW.Call(0, id)
	return windows.Handle(h)
}

func utf16Ptr(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

// copyUTF16 copies s into dst, truncated so dst stays NUL-terminated.
func copyUTF16(dst []uint16, s string) {
	src := windows.StringToUTF16(s)
	if len(src) > len(dst) {
		src = src[:len(dst)]
		src[len(src)-1] = 0
	}
	copy(dst, src)
}

func lastError(r uintptr, err error) error {
	if r != 0 {
		return nil
	}
	if errno, ok := err.(syscall.Errno); ok && errno != 0 {
		return errno
	}
	return syscall.EINVAL
}

func signedLoWord(lp uintptr) int32 { return int32(int16(lp & 0xffff)) }
func signedHiWord(lp uintptr) int32 { return int32(int16((lp >> 16) & 0xffff)) }
func wheelDelta(wp uintptr) int32   { return int32(int16((wp >> 16) & 0xffff)) }
