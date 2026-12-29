package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func systemAutostart() (autostarter, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	units := filepath.Join(config, "systemd", "user")
	return autostartFile{
		path:     filepath.Join(units, systemdUnit),
		active:   filepath.Join(units, "default.target.wants", systemdUnit), // made by "enable"
		render:   serviceUnit,
		enabled:  func() error { return systemctl("enable", systemdUnit) },
		disabled: func() error { return systemctl("disable", systemdUnit) },
	}, nil
}

func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
