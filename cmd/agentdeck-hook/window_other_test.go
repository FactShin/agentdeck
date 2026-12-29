//go:build !windows

package main

import "os/exec"

func withoutWindow(cmd *exec.Cmd) *exec.Cmd { return cmd }
