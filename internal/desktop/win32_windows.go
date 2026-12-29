package desktop

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	usp10    = windows.NewLazySystemDLL("usp10.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	procBeginPaint               = user32.NewProc("BeginPaint")
	procCreateWindowEx           = user32.NewProc("CreateWindowExW")
	procDefWindowProc            = user32.NewProc("DefWindowProcW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procDispatchMessage          = user32.NewProc("DispatchMessageW")
	procEndPaint                 = user32.NewProc("EndPaint")
	procFillRect                 = user32.NewProc("FillRect")
	procFrameRect                = user32.NewProc("FrameRect")
	procGetAncestor              = user32.NewProc("GetAncestor")
	procGetDC                    = user32.NewProc("GetDC")
	procGetMessage               = user32.NewProc("GetMessageW")
	procGetMonitorInfo           = user32.NewProc("GetMonitorInfoW")
	procGetSysColor              = user32.NewProc("GetSysColor")
	procGetThreadDesktop         = user32.NewProc("GetThreadDesktop")
	procGetUserObjectInformation = user32.NewProc("GetUserObjectInformationW")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetWindowLong            = user32.NewProc("GetWindowLongW")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procInvalidateRect           = user32.NewProc("InvalidateRect")
	procIsIconic                 = user32.NewProc("IsIconic")
	procKillTimer                = user32.NewProc("KillTimer")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procPostMessage              = user32.NewProc("PostMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procPostThreadMessage        = user32.NewProc("PostThreadMessageW")
	procRegisterClassEx          = user32.NewProc("RegisterClassExW")
	procRegisterHotKey           = user32.NewProc("RegisterHotKey")
	procRegisterPowerSetting     = user32.NewProc("RegisterPowerSettingNotification")
	procRegisterWindowMessage    = user32.NewProc("RegisterWindowMessageW")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procSetThreadDpiContext      = user32.NewProc("SetThreadDpiAwarenessContext")
	procSetTimer                 = user32.NewProc("SetTimer")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procShowWindow               = user32.NewProc("ShowWindow")
	procShowWindowAsync          = user32.NewProc("ShowWindowAsync")
	procSystemParametersInfo     = user32.NewProc("SystemParametersInfoW")
	procUnregisterHotKey         = user32.NewProc("UnregisterHotKey")
	procUnregisterPowerSetting   = user32.NewProc("UnregisterPowerSettingNotification")
	procUpdateWindow             = user32.NewProc("UpdateWindow")
	procWindowFromPoint          = user32.NewProc("WindowFromPoint")

	procBitBlt                 = gdi32.NewProc("BitBlt")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateFont             = gdi32.NewProc("CreateFontW")
	procCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procGetTextMetrics         = gdi32.NewProc("GetTextMetricsW")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procSetTextColor           = gdi32.NewProc("SetTextColor")

	procScriptStringAnalyse = usp10.NewProc("ScriptStringAnalyse")
	procScriptStringFree    = usp10.NewProc("ScriptStringFree")
	procScriptStringOut     = usp10.NewProc("ScriptStringOut")
	procScriptStringSize    = usp10.NewProc("ScriptString_pSize")

	procDwmFlush          = dwmapi.NewProc("DwmFlush")
	procGetDpiForMonitor  = shcore.NewProc("GetDpiForMonitor")
	procQueryUserState    = shell32.NewProc("SHQueryUserNotificationState")
	procWTSQuerySession   = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSRegisterNotify = wtsapi32.NewProc("WTSRegisterSessionNotification")
	procWTSUnregister     = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
)

const (
	wmDestroy          = 0x0002
	wmPaint            = 0x000f
	wmClose            = 0x0010
	wmQuit             = 0x0012
	wmEraseBackground  = 0x0014
	wmSysColorChange   = 0x0015
	wmSettingChange    = 0x001a
	wmMouseActivate    = 0x0021
	wmDisplayChange    = 0x007e
	wmTimer            = 0x0113
	wmPowerBroadcast   = 0x0218
	wmSessionChange    = 0x02b1
	wmDPIChanged       = 0x02e0
	wmHotkey           = 0x0312
	wmThemeChanged     = 0x031a
	wmApp              = 0x8000
	mouseNoActivate    = 3 // MA_NOACTIVATE
	exTransparent      = 0x00000020
	exToolWindow       = 0x00000080
	exTopmost          = 0x00000008
	exNoActivate       = 0x08000000
	stylePopup         = 0x80000000
	swpNoSize          = 0x0001
	swpNoMove          = 0x0002
	swpNoActivate      = 0x0010
	swpShowWindow      = 0x0040
	gwOwner            = 4
	gaRootOwner        = 3
	modNoRepeat        = 0x4000
	hwndTopmost        = ^uintptr(0)      // -1
	gwlExStyle         = ^uintptr(20 - 1) // -20
	perMonitorAwareV2  = ^uintptr(4 - 1)  // -4
	defaultDPI         = 96
	primaryMonitor     = 1 // MONITOR_DEFAULTTOPRIMARY
	spiGetHighContrast = 0x0042
	spiGetAnimation    = 0x1042 // SPI_GETCLIENTAREAANIMATION
)

type (
	point struct{ x, y int32 }
	size  struct{ cx, cy int32 }

	message struct {
		hwnd    windows.HWND
		id      uint32
		wParam  uintptr
		lParam  uintptr
		time    uint32
		pt      point
		private uint32
	}

	windowClass struct {
		size       uint32
		style      uint32
		proc       uintptr
		clsExtra   int32
		wndExtra   int32
		instance   windows.Handle
		icon       windows.Handle
		cursor     windows.Handle
		background windows.Handle
		menuName   *uint16
		className  *uint16
		iconSmall  windows.Handle
	}

	paintInfo struct {
		dc        uintptr
		erase     int32
		rect      windows.Rect
		restore   int32
		incUpdate int32
		reserved  [32]byte
	}

	monitorInfo struct {
		size    uint32
		monitor windows.Rect
		work    windows.Rect
		flags   uint32
	}

	textMetrics struct {
		height, ascent, descent, internalLeading, externalLeading int32
		aveCharWidth, maxCharWidth, weight, overhang              int32
		aspectX, aspectY                                          int32
		firstChar, lastChar, defaultChar, breakChar               uint16
		italic, underlined, struckOut, pitchAndFamily, charSet    byte
	}

	highContrast struct {
		size   uint32
		flags  uint32
		scheme *uint16
	}
)

// callErr turns a failed call into an error with its name.
func callErr(p *windows.LazyProc, err error) error {
	return fmt.Errorf("%s: %w", p.Name, err)
}

// runMessages handles the messages of the current thread until it is told to
// quit. threadMessage gets those that belong to no window.
func runMessages(threadMessage func(message)) {
	var m message
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if m.hwnd == 0 && threadMessage != nil {
			threadMessage(m)
			continue
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func windowRect(p *windows.LazyProc, hwnd windows.HWND) (windows.Rect, bool) {
	var r windows.Rect
	ok, _, _ := p.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r)))
	return r, ok != 0
}

// windowAt returns the topmost window under a point of the screen.
func windowAt(x, y int32) windows.HWND {
	var r uintptr
	if unsafe.Sizeof(r) == 8 {
		r, _, _ = procWindowFromPoint.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32))
	} else {
		r, _, _ = procWindowFromPoint.Call(uintptr(x), uintptr(y))
	}
	return windows.HWND(r)
}

// cloaked returns why Windows hides a window that is marked visible, or 0.
func cloaked(hwnd windows.HWND) uint32 {
	var reason uint32
	if windows.DwmGetWindowAttribute(hwnd, windows.DWMWA_CLOAKED, unsafe.Pointer(&reason), 4) != nil {
		return 0
	}
	return reason
}

// bitmapHeader is BITMAPINFOHEADER. A negative height puts the first row on top.
type bitmapHeader struct {
	size            uint32
	width, height   int32
	planes, bits    uint16
	compression     uint32
	imageSize       uint32
	perMeterX       int32
	perMeterY       int32
	used, important uint32
}
