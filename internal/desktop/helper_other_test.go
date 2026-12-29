//go:build !windows

package desktop

func consoleVisible() bool { return false }
