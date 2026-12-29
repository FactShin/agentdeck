package desktop

import (
	"errors"
	"math"

	"golang.org/x/sys/windows"
)

// Alive reports whether a process still runs on this computer. It is true
// when there is no way to tell.
func Alive(pid int) bool {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return true
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// Windows answers "invalid parameter" when no process has this id.
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(h)
	// A process that ended still exists while another program holds it open.
	state, err := windows.WaitForSingleObject(h, 0)
	return err != nil || state != windows.WAIT_OBJECT_0
}
