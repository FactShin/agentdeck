package desktop

import (
	"path/filepath"
	"sync"
	"unsafe"

	"agentdeck/internal/engine"
	"golang.org/x/sys/windows"
)

// InFront reports whether the user is typing in this session's window, and no
// other waiting session could be in the same window. Any doubt gives false: a
// session on another computer, an unknown process, or a program with several
// windows. Nothing is kept between calls, because windows and process ids
// change hands.
func InFront(session engine.SessionInfo, others []engine.SessionInfo) bool {
	front := windows.GetForegroundWindow()
	return front != 0 && inFront(front, session, others) && windows.GetForegroundWindow() == front
}

func inFront(front windows.HWND, session engine.SessionInfo, others []engine.SessionInfo) bool {
	chains := make([][]uint32, 0, len(others)+1)
	for _, s := range append([]engine.SessionInfo{session}, others...) {
		chain := sessionProcesses(s)
		if len(chain) == 0 {
			return false
		}
		chains = append(chains, chain)
	}
	found := findWindows(chains)
	if len(found[0]) != 1 || found[0][0] != front {
		return false
	}
	for _, windows := range found[1:] {
		if len(windows) == 0 {
			return false
		}
		for _, w := range windows {
			if w == front {
				return false
			}
		}
	}
	return true
}

// sessionProcesses returns the session's process and those above it.
func sessionProcesses(s engine.SessionInfo) []uint32 {
	if s.Ref.Machine != "" || s.PID <= 0 {
		return nil
	}
	return ancestors(uint32(s.PID), lookUpProcess)
}

func lookUpProcess(pid uint32) (processInfo, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return processInfo{}, false
	}
	defer windows.CloseHandle(h)
	var basic windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation,
		unsafe.Pointer(&basic), uint32(unsafe.Sizeof(basic)), nil) != nil {
		return processInfo{}, false
	}
	var started, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &started, &exited, &kernel, &user) != nil {
		return processInfo{}, false
	}
	// The native form of the path is many times faster to get than the one with
	// a drive letter, and only the file name matters here. A path that is too
	// long fails, which ends the search and counts as doubt.
	const nativePath = 1 // PROCESS_NAME_NATIVE
	var path [1024]uint16
	length := uint32(len(path))
	if windows.QueryFullProcessImageName(h, nativePath, &path[0], &length) != nil {
		return processInfo{}, false
	}
	return processInfo{
		parent:  uint32(basic.InheritedFromUniqueProcessId),
		started: started.Nanoseconds(),
		name:    filepath.Base(windows.UTF16ToString(path[:length])),
	}, true
}

// findWindows returns, for each chain of processes, the windows its session
// may be in, topmost first. More than one means that Windows does not tell
// which one it is.
func findWindows(chains [][]uint32) [][]windows.HWND {
	wanted := make(map[uint32][]windows.HWND)
	for _, chain := range chains {
		for _, pid := range chain {
			wanted[pid] = nil
		}
	}
	terminal := make(map[uint32]windows.HWND)
	for _, w := range topLevelWindows() {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		if _, ok := wanted[pid]; !ok {
			continue
		}
		if className(w) == "PseudoConsoleWindow" {
			if t := terminalOf(w); t != 0 {
				terminal[pid] = t
			}
		} else if isMainWindow(w) {
			wanted[pid] = append(wanted[pid], w)
		}
	}
	found := make([][]windows.HWND, len(chains))
	for i, chain := range chains {
		for _, pid := range chain {
			if t := terminal[pid]; t != 0 {
				found[i] = []windows.HWND{t}
			} else {
				found[i] = wanted[pid]
			}
			if len(found[i]) > 0 {
				break
			}
		}
	}
	return found
}

// terminalOf returns the terminal window that shows a pseudo console, or 0.
//
// A console program in Windows Terminal has a hidden stand-in window. Terminal
// makes its real window the owner, and moves that along with the tab. This is
// exact even with several Terminal windows, which all belong to one process,
// and when Terminal is not a parent of the program.
func terminalOf(pseudo windows.HWND) windows.HWND {
	r, _, _ := procGetAncestor.Call(uintptr(pseudo), gaRootOwner)
	owner := windows.HWND(r)
	if owner == pseudo || owner == 0 || !windows.IsWindowVisible(owner) {
		return 0
	}
	return owner
}

// isMainWindow reports whether a window is one the user would switch to.
func isMainWindow(w windows.HWND) bool {
	const hiddenByApp = 1 // DWM_CLOAKED_APP. A window on another virtual desktop has another value.
	if !windows.IsWindowVisible(w) {
		return false
	}
	if owner, _, _ := procGetWindow.Call(uintptr(w), gwOwner); owner != 0 {
		return false
	}
	style, _, _ := procGetWindowLong.Call(uintptr(w), gwlExStyle)
	return style&(exToolWindow|exNoActivate) == 0 && cloaked(w)&hiddenByApp == 0
}

func className(w windows.HWND) string {
	var buf [64]uint16
	n, err := windows.GetClassName(w, &buf[0], int32(len(buf)))
	if err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// Windows never frees a callback, so there is one, and it fills one list.
var (
	enumMu      sync.Mutex
	enumWindows []windows.HWND
	enumProc    = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(w windows.HWND, _ uintptr) uintptr {
			enumWindows = append(enumWindows, w)
			return 1
		})
	})
)

// topLevelWindows lists all windows, topmost first.
func topLevelWindows() []windows.HWND {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumWindows = enumWindows[:0]
	// An error can only cut the list short, and a missing window means doubt.
	_ = windows.EnumWindows(enumProc(), nil)
	return append([]windows.HWND(nil), enumWindows...)
}
