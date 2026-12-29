package main

import (
	"os/exec"
	"syscall"
)

// withoutWindow starts the command the way Codex does, without a console.
func withoutWindow(cmd *exec.Cmd) *exec.Cmd {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}
