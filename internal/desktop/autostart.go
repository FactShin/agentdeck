package desktop

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// SetAutostart makes this user's login start the program exe with args, or
// takes that back. It takes effect at the next login and does not start or
// stop anything now. what says in one sentence what was done, for the user.
func SetAutostart(on bool, exe string, args []string) (what string, err error) {
	a, err := systemAutostart()
	if err != nil {
		return "", fmt.Errorf("change start at login: %w", err)
	}
	if on {
		if err := checkProgram(exe, args); err != nil {
			return "", fmt.Errorf("start at login: %w", err)
		}
		what, err = a.enable(exe, args)
	} else {
		what, err = a.disable()
	}
	if err != nil {
		return "", fmt.Errorf("change start at login: %w", err)
	}
	return what, nil
}

// AutostartState reports whether this user's login starts agentdeck. what says
// it in one sentence, for the user.
func AutostartState() (on bool, what string, err error) {
	a, err := systemAutostart()
	if err == nil {
		on, what, err = a.state()
	}
	if err != nil {
		return false, "", fmt.Errorf("read start at login: %w", err)
	}
	return on, what, nil
}

// autostarter is one system's way of starting a program at login. Every part
// that changes the system sits behind a function or path the tests replace.
type autostarter interface {
	enable(exe string, args []string) (what string, err error)
	disable() (what string, err error)
	state() (on bool, what string, err error)
}

const (
	whatOn  = "agentdeck starts when you log in."
	whatOff = "agentdeck does not start when you log in."
)

func checkProgram(exe string, args []string) error {
	if !filepath.IsAbs(exe) {
		return errors.New("the program needs a full path")
	}
	info, err := os.Stat(exe)
	if err != nil {
		return errors.New("the program was not found")
	}
	if info.IsDir() {
		return errors.New("the program is a folder")
	}
	for _, s := range append([]string{exe}, args...) {
		if strings.ContainsFunc(s, unicode.IsControl) {
			return errors.New("the program's path and arguments can't contain control characters")
		}
	}
	return nil
}

// autostartFile starts agentdeck through a file the system reads at login. It
// is a LaunchAgent on macOS and a systemd user unit on Linux.
type autostartFile struct {
	path   string
	active string // exists while the system would start agentdeck
	render func(exe string, args []string) (string, error)
	// enabled and disabled run after the file was written and before it is
	// removed. Both may be nil.
	enabled, disabled func() error
}

func (a autostartFile) enable(exe string, args []string) (string, error) {
	text, err := a.render(exe, args)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return "", err
	}
	if err := replaceFile(a.path, text); err != nil {
		return "", err
	}
	if a.enabled != nil {
		if err := a.enabled(); err != nil {
			return "", errors.Join(err, os.Remove(a.path))
		}
	}
	return whatOn + " The file for it is " + a.path, nil
}

func (a autostartFile) disable() (string, error) {
	if _, err := os.Lstat(a.path); errors.Is(err, fs.ErrNotExist) {
		return whatOff, nil
	}
	if a.disabled != nil {
		if err := a.disabled(); err != nil {
			return "", err
		}
	}
	if err := os.Remove(a.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return whatOff, nil
}

func (a autostartFile) state() (bool, string, error) {
	_, err := os.Lstat(a.active)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, whatOff, nil
	case err != nil:
		return false, "", err
	}
	return true, whatOn + " The file for it is " + a.path, nil
}

// replaceFile never leaves a half-written file behind.
func replaceFile(path, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agentdeck-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(text)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

const launchAgentLabel = "agentdeck.companion"

// launchAgent is the property list that macOS loads at login.
func launchAgent(exe string, args []string) (string, error) {
	var list strings.Builder
	for _, s := range append([]string{exe}, args...) {
		list.WriteString("\t\t<string>")
		if err := xml.EscapeText(&list, []byte(s)); err != nil {
			return "", err
		}
		list.WriteString("</string>\n")
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchAgentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
` + list.String() + `	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
`, nil
}

const systemdUnit = "agentdeck.service"

// serviceUnit is the unit that systemd starts at login.
func serviceUnit(exe string, args []string) (string, error) {
	words := []string{quoteSystemd(exe)}
	for _, arg := range args {
		// Only arguments replace $NAME, the program's path does not.
		words = append(words, strings.ReplaceAll(quoteSystemd(arg), "$", "$$"))
	}
	return `[Unit]
Description=agentdeck companion
# Give up when it cannot start, for example because of a mistake in the settings.
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
ExecStart=` + strings.Join(words, " ") + `
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, nil
}

func quoteSystemd(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
}
