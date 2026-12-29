package install

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agentdeck/internal/wire"
)

// echoVariable makes the test program act as the hook program: it prints its
// arguments and what it got on stdin.
const echoVariable = "AGENTDECK_TEST_ECHO"

func TestMain(m *testing.M) {
	if os.Getenv(echoVariable) != "" {
		input, _ := io.ReadAll(os.Stdin)
		fmt.Printf("%q %s", os.Args[1:], input)
		return
	}
	if dir := os.Getenv(applyVariable); dir != "" {
		applyForever(dir)
	}
	os.Exit(m.Run())
}

func TestIsOurs(t *testing.T) {
	tests := []struct {
		handler string
		want    bool
	}{
		{`{"type":"command","command":"C:\\Users\\you\\my tools\\agentdeck-hook.exe","args":["claude"]}`, true},
		{`{"type":"command","command":"/home/you/bin/agentdeck-hook","args":[]}`, true},
		{`{"type":"command","command":"C:\\TOOLS\\AGENTDECK-HOOK.EXE","args":[]}`, true},
		{`{"type":"command","command":"C:\\tools\\agentdeck-hook.EXE","args":[]}`, true},
		{`{"type":"command","command":"/home/you/bin/agentdeck-hook claude"}`, true},
		{`{"type":"command","command":"\"C:/my tools/agentdeck-hook.exe\" claude"}`, true},
		{`{"type":"command","command":"& 'C:\\my tools\\agentdeck-hook.exe' codex"}`, true},
		{`{"type":"command","command":"'/home/you/it'\\''s/agentdeck-hook' codex"}`, true},
		{`{"type":"command","command":"other","commandWindows":"& 'C:\\x\\agentdeck-hook.exe' codex"}`, true},
		{`{"type":"command","command":"cat /home/you/agentdeck-hook"}`, false},
		{`{"type":"command","command":"/home/you/agentdeck-hook/run"}`, false},
		{`{"type":"command","command":"agentdeck-hook.sh"}`, false},
		{`{"type":"command","command":""}`, false},
		{`{"type":"command"}`, false},
		{`{"type":"prompt","command":"agentdeck-hook"}`, false},
		{`{"command":7,"type":"command"}`, false},
	}
	for _, test := range tests {
		doc, err := parseDocument([]byte(test.handler))
		if err != nil {
			t.Fatal(err)
		}
		if got := doc.isOurs(doc.root); got != test.want {
			t.Errorf("%s: got %v", test.handler, got)
		}
	}
}

// TestCommandsSurviveTheShell runs the Codex command line the way Codex does, from
// a folder whose name has everything a shell could trip over.
func TestCommandsSurviveTheShell(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	folder := "it's a \u2019test\u2019 $HOME `x` & (y) %PATH%"
	name, shell, key := "agentdeck-hook", []string{"sh", "-c"}, "command"
	if runtime.GOOS == "windows" {
		name, shell, key = "agentdeck-hook.exe", []string{"powershell", "-NoProfile", "-Command"}, "commandWindows"
	}
	program := filepath.Join(t.TempDir(), folder, name)
	if err := os.Mkdir(filepath.Dir(program), 0o700); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, content, 0o700); err != nil {
		t.Fatal(err)
	}

	change := install(t, wire.Codex, "{}", program)
	doc, err := load(change.After())
	if err != nil {
		t.Fatal(err)
	}
	handler := doc.handler("PermissionRequest", doc.ours("PermissionRequest")[0])
	line := doc.text(handler.get(key))
	if runtime.GOOS == "windows" {
		line += "\nif ($?) { exit 0 }\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\nexit 1"
	}
	cmd := exec.Command(shell[0], append(shell[1:], line)...)
	cmd.Env = append(os.Environ(), echoVariable+"=1")
	cmd.Stdin = strings.NewReader(`{"a":"é"}`)
	out, err := cmd.CombinedOutput()
	if want := `["-wait" "110" "codex"] {"a":"é"}`; err != nil || strings.TrimSpace(string(out)) != want {
		t.Errorf("got %q, %v, want %q", out, err, want)
	}
}
