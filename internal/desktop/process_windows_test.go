package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// TestArgumentsArriveUnchanged starts a real program. Only the flags differ
// from OpenTerminal, so that no window opens.
func TestArgumentsArriveUnchanged(t *testing.T) {
	parent := t.TempDir()
	for i, name := range []string{"web-shop", "with space", "a&calc;b", "%PATH% it's x^y(z)! \u00e9"} {
		cwd := filepath.Join(parent, name)
		if err := os.Mkdir(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		report := filepath.Join(parent, "report", string(rune('a'+i)))
		_ = os.Mkdir(filepath.Dir(report), 0o700)
		t.Setenv(helperEnv, report)
		argv := []string{os.Args[0], "-d", "{cwd}", `say "hi"`, `ends in \`, "", "last"}
		program, args, _, err := terminalCommand(argv, cwd+`\`)
		if err != nil {
			t.Fatal(err)
		}
		if err := createProcess(program, args, cwd, windows.CREATE_NO_WINDOW); err != nil {
			t.Fatal(err)
		}
		got := readReport(t, report)
		if want := []string{"-d", cwd, `say "hi"`, `ends in \`, "", "last"}; !slices.Equal(got.Args, want) {
			t.Errorf("got %q, want %q", got.Args, want)
		}
		if !strings.EqualFold(got.Dir, cwd) {
			t.Errorf("started in %q, want %q", got.Dir, cwd)
		}
	}
}

func TestFindProgramRefusesBatchFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"agent.cmd", "agent.BAT"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("@exit"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := findProgram(path); err == nil || !strings.Contains(err.Error(), "batch file") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	t.Setenv("PATH", dir)
	if _, err := findProgram("wt.exe"); err == nil || !strings.Contains(err.Error(), "Windows Terminal") {
		t.Errorf("a missing Windows Terminal gave %v", err)
	}
}

func TestPlainPath(t *testing.T) {
	for in, want := range map[string]string{
		`\\?\C:\Code\web-shop`:          `C:\Code\web-shop`,
		`\\?\UNC\server\share\web-shop`: `\\server\share\web-shop`,
		`\\server\share`:                `\\server\share`,
		`\\?\GLOBALROOT\Device\x`:       `\\?\GLOBALROOT\Device\x`,
		`C:\Code`:                       `C:\Code`,
	} {
		if got := plainPath(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

// TestHiddenStart runs the command line from the Run key the way Windows does
// at login, with a console allowed, and looks for windows while it runs.
func TestHiddenStart(t *testing.T) {
	report := filepath.Join(t.TempDir(), "my report")
	t.Setenv(helperEnv, report)
	t.Setenv(helperWaitEnv, "300ms")
	line, err := hiddenCommand(os.Args[0], []string{"run", "a b", `q"q`, "50%"})
	if err != nil {
		t.Fatal(err)
	}
	words, err := windows.DecomposeCommandLine(line)
	if err != nil {
		t.Fatal(err)
	}
	if err := createProcess(words[0], words, "", windows.CREATE_NEW_CONSOLE); err != nil {
		t.Fatal(err)
	}
	got := readReport(t, report)
	if want := []string{"run", "a b", `q"q`, "50%"}; !slices.Equal(got.Args, want) {
		t.Errorf("got %q, want %q", got.Args, want)
	}
	if got.ConsoleVisible {
		t.Error("the program has a visible console window")
	}
	for Alive(got.PID) {
		// The nearest process with a window must not be the program or conhost.
		chain := ancestors(uint32(got.PID), lookUpProcess)
		if len(chain) > 2 {
			chain = chain[:2]
		}
		if found := findWindows([][]uint32{chain})[0]; len(found) != 0 {
			t.Fatalf("a window of class %s is on the screen", className(found[0]))
		}
	}
}

func TestAutostartRun(t *testing.T) {
	line, found, off := "", false, false
	var failure error
	a := autostartRun{
		read:        func() (string, bool, error) { return line, found, failure },
		write:       func(s string) error { line, found = s, failure == nil; return failure },
		remove:      func() error { line, found = "", false; return failure },
		switchedOff: func() bool { return off },
	}
	exe := `C:\Users\you\my tools\agentdeck.exe`
	what, err := a.enable(exe, []string{"run"})
	if err != nil || !strings.HasPrefix(what, whatOn) {
		t.Errorf("got %q, %v", what, err)
	}
	if want := `\conhost.exe --headless -- "` + exe + `" run`; !strings.HasSuffix(line, want) {
		t.Errorf("wrote %q, want it to end in %q", line, want)
	}
	if on, _, err := a.state(); !on || err != nil {
		t.Errorf("state is %v, %v", on, err)
	}
	off = true
	if on, what, _ := a.state(); on || !strings.Contains(what, "Task Manager") {
		t.Errorf("switched off, but the state is %v, %q", on, what)
	}
	off = false
	if _, err := a.disable(); err != nil {
		t.Error(err)
	}
	if on, _, _ := a.state(); on {
		t.Error("still on")
	}
	if _, err := a.enable(`C:\`+strings.Repeat("x", 250)+`\agentdeck.exe`, nil); err == nil || found {
		t.Errorf("a line that is too long for the Run key was written: %v", err)
	}
	failure = errors.New("access denied")
	if _, err := a.enable(exe, nil); err == nil {
		t.Error("a failed write was not reported")
	}
	if _, _, err := a.state(); err == nil {
		t.Error("a failed read was not reported")
	}
}
