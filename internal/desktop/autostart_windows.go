package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKeyPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runName         = "agentdeck"
	runLimit        = 260 // Windows ignores longer lines in the Run key
)

// autostartRun starts agentdeck through the user's Run key.
type autostartRun struct {
	read   func() (line string, found bool, err error)
	write  func(line string) error
	remove func() error
	// switchedOff reports whether the user turned the entry off in Task Manager.
	switchedOff func() bool
}

func systemAutostart() (autostarter, error) {
	return autostartRun{
		read:        readRunKey,
		write:       writeRunKey,
		remove:      removeFromRunKey,
		switchedOff: offInTaskManager,
	}, nil
}

func (a autostartRun) enable(exe string, args []string) (string, error) {
	line, err := hiddenCommand(exe, args)
	if err != nil {
		return "", err
	}
	if err := a.write(line); err != nil {
		return "", err
	}
	_, what, err := a.state()
	return what, err
}

func (a autostartRun) disable() (string, error) {
	return whatOff, a.remove()
}

func (a autostartRun) state() (bool, string, error) {
	line, found, err := a.read()
	switch {
	case err != nil:
		return false, "", err
	case !found:
		return false, whatOff, nil
	case a.switchedOff():
		return false, "agentdeck is set to start when you log in, but it is turned off in Task Manager. " +
			"Turn it on there under Startup apps.", nil
	}
	return true, whatOn + " Windows runs: " + line, nil
}

// hiddenCommand is a command line that runs a console program without showing
// a window. conhost is the program behind every classic console window, and
// with --headless it makes a console that is not on the screen. Microsoft does
// not document the option.
func hiddenCommand(exe string, args []string) (string, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	words := append([]string{filepath.Join(system, "conhost.exe"), "--headless", "--", exe}, args...)
	line := windows.ComposeCommandLine(words)
	if n := len(utf16.Encode([]rune(line))); n > runLimit {
		return "", fmt.Errorf("the command is %d characters long and Windows allows %d. Move agentdeck to a folder with a shorter path", n, runLimit)
	}
	return line, nil
}

func readRunKey() (string, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer key.Close()
	line, _, err := key.GetStringValue(runName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	return line, err == nil, err
}

func writeRunKey(line string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(runName, line)
}

func removeFromRunKey() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.DeleteValue(runName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func offInTaskManager() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, approvedKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	// Not documented: an odd first byte means that the user turned it off.
	state, _, err := key.GetBinaryValue(runName)
	return err == nil && len(state) > 0 && state[0]&1 == 1
}
