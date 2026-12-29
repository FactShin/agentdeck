package desktop

import "golang.org/x/sys/windows"

var procGetConsoleWindow = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow")

func consoleVisible() bool {
	w, _, _ := procGetConsoleWindow.Call()
	return w != 0 && windows.IsWindowVisible(windows.HWND(w))
}
