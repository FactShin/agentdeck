package desktop

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func findProgram(name string) (string, error) {
	path, err := exec.LookPath(name)
	switch {
	case errors.Is(err, exec.ErrDot):
		return "", fmt.Errorf("%s is only in the current folder, write its full path in agentdeck.toml", name)
	case err != nil && terminals[programName(name)]:
		return "", errors.New("Windows Terminal (wt.exe) was not found. Install it, or change [new_session] in agentdeck.toml")
	case err != nil:
		return "", fmt.Errorf("%s was not found. Install it, or change [new_session] in agentdeck.toml", name)
	}
	if ext := filepath.Ext(path); strings.EqualFold(ext, ".bat") || strings.EqualFold(ext, ".cmd") {
		// Windows runs these through cmd.exe, which reads commands in arguments.
		return "", fmt.Errorf("%s is a batch file. Use a program that ends in .exe", name)
	}
	return path, nil
}

// plainPath turns the long form some programs report, such as
// \\?\C:\Code\web-shop, into the usual one.
func plainPath(path string) string {
	if rest, ok := strings.CutPrefix(path, `\\?\UNC\`); ok {
		return `\\` + rest
	}
	if rest, ok := strings.CutPrefix(path, `\\?\`); ok && len(rest) > 2 && rest[1] == ':' {
		return rest
	}
	return path
}

// startDetached gives a console program a window of its own. It does not
// change programs that bring their own window.
func startDetached(program string, args []string, dir string) error {
	return createProcess(program, args, dir, windows.CREATE_NEW_CONSOLE)
}

// createProcess is used instead of os/exec, which always hands its own input
// and output to the new program.
func createProcess(program string, args []string, dir string, flags uint32) error {
	app, err := windows.UTF16PtrFromString(program)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return err
	}
	var folder *uint16
	if dir != "" {
		if folder, err = windows.UTF16PtrFromString(dir); err != nil {
			return err
		}
	}
	const inheritHandles = false
	startup := windows.StartupInfo{}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var process windows.ProcessInformation
	if err := windows.CreateProcess(app, line, nil, nil, inheritHandles, flags, nil, folder, &startup, &process); err != nil {
		return err
	}
	windows.CloseHandle(process.Thread)
	windows.CloseHandle(process.Process)
	return nil
}
