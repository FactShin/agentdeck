package desktop

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLaunchAgent(t *testing.T) {
	text, err := launchAgent("/Users/you/bin/agent & <deck>", []string{"run", `a "b"`})
	if err != nil {
		t.Fatal(err)
	}
	var plist struct {
		Strings []string `xml:"dict>string"`
		Args    []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal([]byte(text), &plist); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/Users/you/bin/agent & <deck>", "run", `a "b"`}; !slices.Equal(plist.Args, want) {
		t.Errorf("got %q, want %q", plist.Args, want)
	}
	if !slices.Equal(plist.Strings, []string{launchAgentLabel}) {
		t.Errorf("label is %q", plist.Strings)
	}
}

func TestServiceUnit(t *testing.T) {
	text, err := serviceUnit("/home/you/my $bin/agentdeck", []string{"run", `50% $HOME "q" \`})
	if err != nil {
		t.Fatal(err)
	}
	want := `ExecStart="/home/you/my $bin/agentdeck" "run" "50%% $$HOME \"q\" \\"` + "\n"
	if !strings.Contains(text, want) {
		t.Errorf("got:\n%s\nwant the line:\n%s", text, want)
	}
}

func TestAutostartFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "folder", "agentdeck.service")
	var calls []string
	a := autostartFile{
		path: path, active: path, render: serviceUnit,
		enabled:  func() error { calls = append(calls, "enable"); return nil },
		disabled: func() error { calls = append(calls, "disable"); return nil },
	}
	check := func(want bool) {
		t.Helper()
		if on, what, err := a.state(); err != nil || on != want || what == "" {
			t.Errorf("state is %v, %q, %v, want %v", on, what, err, want)
		}
	}
	check(false)
	if _, err := a.disable(); err != nil {
		t.Error(err)
	}
	for range 2 { // the second time replaces the file
		if what, err := a.enable("/usr/local/bin/agentdeck", []string{"run"}); err != nil || !strings.Contains(what, path) {
			t.Errorf("got %q, %v", what, err)
		}
	}
	check(true)
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".agentdeck-*")); len(left) != 0 {
		t.Errorf("temporary files are left: %q", left)
	}
	if _, err := a.disable(); err != nil {
		t.Error(err)
	}
	check(false)
	if !slices.Equal(calls, []string{"enable", "enable", "disable"}) {
		t.Errorf("calls were %q", calls)
	}

	a.enabled = func() error { return errors.New("no systemd here") }
	if _, err := a.enable("/usr/local/bin/agentdeck", nil); err == nil {
		t.Error("a failed step was not reported")
	}
	check(false)
}

func TestCheckProgram(t *testing.T) {
	if err := checkProgram(os.Args[0], []string{"run"}); err != nil {
		t.Error(err)
	}
	for _, exe := range []string{"", "agentdeck", t.TempDir(), filepath.Join(t.TempDir(), "gone")} {
		if checkProgram(exe, nil) == nil {
			t.Errorf("%q was accepted", exe)
		}
	}
	if checkProgram(os.Args[0], []string{"a\nb"}) == nil {
		t.Error("a line break in an argument was accepted")
	}
}
