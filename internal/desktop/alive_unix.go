//go:build !windows

package desktop

import (
	"errors"
	"syscall"
)

// Alive reports whether a process still runs on this computer. It is true
// when there is no way to tell.
func Alive(pid int) bool {
	if pid <= 0 {
		return true
	}
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
