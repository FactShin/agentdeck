package desktop

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// visibleToUser reports whether nothing keeps the user from seeing the window.
// It cannot know about a locked session or a display that is off. The window
// is told about those.
func visibleToUser(hwnd windows.HWND) bool {
	if !windows.IsWindowVisible(hwnd) || cloaked(hwnd) != 0 || !desktopHasInput() || exclusiveFullScreen() {
		return false
	}
	if uncovered(hwnd) {
		return true
	}
	// Another always-on-top window is in front. Take the top place back.
	procSetWindowPos.Call(uintptr(hwnd), hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	return uncovered(hwnd)
}

// uncovered asks which window is topmost at points spread over the card.
// Click-through overlays do not count, because one can see past them.
func uncovered(hwnd windows.HWND) bool {
	const across, down = 8, 8
	r, ok := windowRect(procGetWindowRect, hwnd)
	if !ok {
		return false
	}
	w, h := r.Right-r.Left, r.Bottom-r.Top
	for i := int32(0); i < across; i++ {
		for j := int32(0); j < down; j++ {
			x := r.Left + (2*i+1)*w/(2*across)
			y := r.Top + (2*j+1)*h/(2*down)
			if windowAt(x, y) != hwnd {
				return false
			}
		}
	}
	return true
}

// desktopHasInput is false while Windows shows its secure desktop, for example
// for an administrator prompt.
func desktopHasInput() bool {
	const objectIO = 6 // UOI_IO
	desktop, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	var receiving, needed uint32
	ok, _, _ := procGetUserObjectInformation.Call(desktop, objectIO,
		uintptr(unsafe.Pointer(&receiving)), 4, uintptr(unsafe.Pointer(&needed)))
	return ok != 0 && receiving != 0
}

// exclusiveFullScreen is true while a game owns the whole screen. No other
// window can be seen then.
func exclusiveFullScreen() bool {
	const runningFullScreen = 3 // QUNS_RUNNING_D3D_FULL_SCREEN
	var state uint32
	r, _, _ := procQueryUserState.Call(uintptr(unsafe.Pointer(&state)))
	return r == 0 && state == runningFullScreen
}

func (w *cardWindow) watchSession() {
	const thisSession = 0 // NOTIFY_FOR_THIS_SESSION
	procWTSRegisterNotify.Call(uintptr(w.hwnd), thisSession)
	w.locked = sessionLocked()
}

func (w *cardWindow) sessionChanged(event uintptr) {
	const (
		consoleDisconnect = 0x2
		remoteDisconnect  = 0x4
		sessionLock       = 0x7
		sessionUnlock     = 0x8
	)
	switch event {
	case consoleDisconnect, remoteDisconnect, sessionLock:
		w.locked = true
	case sessionUnlock:
		w.locked = false
	default:
		w.locked = sessionLocked()
	}
	w.seenAgain()
}

// sessionLocked asks for the state at start, when no message has come yet.
func sessionLocked() bool {
	const (
		currentSession = 0xffffffff
		sessionInfoEx  = 25 // WTSSessionInfoEx
		flagLocked     = 0  // WTS_SESSIONSTATE_LOCK
	)
	var info *struct {
		level, _              uint32
		session, state, flags uint32
	}
	var length uint32
	ok, _, _ := procWTSQuerySession.Call(0, currentSession, sessionInfoEx,
		uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&length)))
	if ok == 0 || info == nil {
		return false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	return length >= uint32(unsafe.Sizeof(*info)) && info.level == 1 && info.flags == flagLocked
}

// consoleDisplayState is the power setting for the display being on, dimmed
// or off, GUID_CONSOLE_DISPLAY_STATE.
var consoleDisplayState = windows.GUID{
	Data1: 0x6fe69556, Data2: 0x704a, Data3: 0x47a0,
	Data4: [8]byte{0x8f, 0x24, 0xc2, 0x8d, 0x93, 0x6f, 0xda, 0x47},
}

// powerSetting is POWERBROADCAST_SETTING with a number as its data.
type powerSetting struct {
	setting windows.GUID
	length  uint32
	value   uint32
}

func (w *cardWindow) watchDisplay() {
	const windowHandle = 0 // DEVICE_NOTIFY_WINDOW_HANDLE
	w.power, _, _ = procRegisterPowerSetting.Call(uintptr(w.hwnd),
		uintptr(unsafe.Pointer(&consoleDisplayState)), windowHandle)
}

func (w *cardWindow) powerChanged(event, lParam uintptr) {
	const (
		settingChange = 0x8013 // PBT_POWERSETTINGCHANGE
		displayOff    = 0
	)
	if event != settingChange || lParam == 0 {
		return
	}
	// lParam is a pointer that Windows owns until this message is handled.
	s := *(**powerSetting)(unsafe.Pointer(&lParam))
	if s.setting != consoleDisplayState || s.length != 4 {
		return
	}
	w.displayOff = s.value == displayOff
	w.seenAgain()
}

// seenAgain draws the card anew, because drawing can fail while the session is
// locked, and then checks it.
func (w *cardWindow) seenAgain() {
	if w.content.empty() {
		return
	}
	if !w.locked && !w.displayOff {
		w.repaint()
	}
	w.check()
}

func (w *cardWindow) unwatch() {
	procWTSUnregister.Call(uintptr(w.hwnd))
	if w.power != 0 {
		procUnregisterPowerSetting.Call(w.power)
	}
}
