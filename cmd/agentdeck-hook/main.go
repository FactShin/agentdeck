// Command agentdeck-hook is started by Claude Code and Codex. It passes one
// hook call to the companion and always exits with 0.
package main

import (
	"os"
	"os/signal"
	"syscall"

	"agentdeck/internal/hookclient"
)

func main() {
	// Go ends the program at the first if stdout is a closed pipe. At the second
	// it prints a trace and exits with 2, which Codex takes as a refusal.
	signal.Ignore(syscall.SIGPIPE, syscall.SIGQUIT)
	hookclient.Main(os.Args[1:], os.Stdin, os.Stdout, os.Getenv)
}
