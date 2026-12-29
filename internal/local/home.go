// Package local owns the private agentdeck folder and the socket in it that
// hook processes connect to. See docs/design.md, "Private local socket".
package local

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// HomeVariable is the environment variable that moves the agentdeck folder.
const HomeVariable = "AGENTDECK_HOME"

// Home returns the full path of the agentdeck folder: AGENTDECK_HOME if it is
// set, otherwise .agentdeck in the user's home folder.
func Home() (string, error) {
	if dir := os.Getenv(HomeVariable); dir != "" {
		// Hooks run in the project's folder, so a relative path would let a
		// project bring its own agentdeck folder.
		if !filepath.IsAbs(dir) {
			return "", errors.New(HomeVariable + " has to be a full path, not a relative one")
		}
		return filepath.Clean(dir), nil
	}
	user, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(user) {
		return "", errors.New("can't find your home folder. Set " + HomeVariable + " to a full path")
	}
	return filepath.Join(user, ".agentdeck"), nil
}

// maxSocketPath is below the smallest limit of the supported systems, which is
// 103 bytes on macOS.
const maxSocketPath = 100

// SocketPath returns where the companion listens for hooks. It fails if the
// path is longer than the system allows for a socket.
func SocketPath(home string) (string, error) {
	path := filepath.Join(home, "run", "hook.sock")
	if len(path) > maxSocketPath {
		return "", fmt.Errorf("the agentdeck folder's path is too long: its socket needs %d bytes and the limit is %d. Set %s to a shorter path",
			len(path), maxSocketPath, HomeVariable)
	}
	return path, nil
}
