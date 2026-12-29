//go:build !windows

package desktop

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
)

func findProgram(name string) (string, error) {
	path, err := exec.LookPath(name)
	if errors.Is(err, exec.ErrDot) {
		return "", fmt.Errorf("%s is only in the current folder, write its full path in agentdeck.toml", name)
	}
	if err != nil {
		return "", fmt.Errorf("%s was not found. Install it, or change [new_session] in agentdeck.toml", name)
	}
	return path, nil
}

func plainPath(path string) string { return path }

func startDetached(program string, args []string, dir string) error {
	cmd := exec.Cmd{Path: program, Args: args, Dir: dir, SysProcAttr: &syscall.SysProcAttr{Setsid: true}}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // only so that no zombie is left behind
	return nil
}
