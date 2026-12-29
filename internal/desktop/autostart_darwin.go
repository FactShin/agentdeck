package desktop

import (
	"os"
	"path/filepath"
)

// systemAutostart needs no command: macOS loads every file in this folder at
// login.
func systemAutostart() (autostarter, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist")
	return autostartFile{path: path, active: path, render: launchAgent}, nil
}
