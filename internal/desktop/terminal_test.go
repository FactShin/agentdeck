package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestPutFolder(t *testing.T) {
	const cwd = `C:\Code\a&b;c`
	for _, tc := range []struct {
		argv []string
		want string // the changed argument, empty when it has to be refused
	}{
		{[]string{"wt.exe", "-d", "{cwd}", "claude"}, `C:\Code\a&b\;c`},
		{[]string{`C:\Tools\WT.EXE`, "new-tab", "--startingDirectory", "{cwd}", "codex"}, `C:\Code\a&b\;c`},
		{[]string{"wt", "--startingDirectory={cwd}", "claude"}, `--startingDirectory=C:\Code\a&b\;c`},
		{[]string{"alacritty.exe", "--working-directory", "{cwd}"}, cwd},
		{[]string{"gnome-terminal", "--working-directory={cwd}", "--", "claude"}, "--working-directory=" + cwd},
		{[]string{"wt.exe", "-d", "{cwd}", ";", "split-pane", "cmd.exe"}, `C:\Code\a&b\;c`},

		{[]string{"wt.exe", "claude", "--add-dir", "{cwd}"}, ""},
		{[]string{"cmd.exe", "/k", "{cwd}"}, ""},
		{[]string{"wt.exe", "cmd", "-d", "{cwd}"}, ""},
		{[]string{"/bin/bash", "-c", "{cwd}"}, ""},
		{[]string{"open", "cd {cwd} && claude"}, ""},
		{[]string{"open", "'{cwd}'"}, ""},
		{[]string{"{cwd}/run.exe"}, ""},
	} {
		got, err := putFolder(tc.argv, cwd)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%q was accepted as %q", tc.argv, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.argv, err)
			continue
		}
		if len(got) != len(tc.argv) || !slices.Contains(got, tc.want) {
			t.Errorf("%q: got %q", tc.argv, got)
		}
	}
}

// terminalSplit does what Windows Terminal does with its arguments, after
// _addCommandsForArg and Commandline::AddArg in its source.
func terminalSplit(args []string) (commands [][]string) {
	delimiter := regexp.MustCompile(`^;|[^\\];`)
	commands = [][]string{nil}
	add := func(arg string) {
		last := &commands[len(commands)-1]
		*last = append(*last, strings.ReplaceAll(arg, `\;`, ";"))
	}
	for _, arg := range args {
		for {
			at := delimiter.FindStringIndex(arg)
			if at == nil {
				add(arg)
				break
			}
			if at[1] > 1 {
				add(arg[:at[1]-1])
			}
			commands = append(commands, nil)
			if arg = arg[at[1]:]; arg == "" {
				break
			}
		}
	}
	return commands
}

func TestFolderCannotAddTerminalCommands(t *testing.T) {
	if got := terminalSplit([]string{"-d", "a;calc"}); len(got) != 2 {
		t.Fatalf("the model of Windows Terminal does not split: %q", got)
	}
	for _, folder := range []string{
		`C:\Code\web-shop`, `C:\a;calc.exe`, `C:\a\;calc.exe`, `C:\;;;`, `C:\a; new-tab calc`, `C:\x;`, `C:\%PATH%;b`,
		`\\server\share\a;b`,
	} {
		args, err := putFolder([]string{"wt.exe", "-d", "{cwd}", "claude"}, folder)
		if err != nil {
			t.Fatal(err)
		}
		got := terminalSplit(args[1:])
		if len(got) != 1 || !slices.Equal(got[0], []string{"-d", folder, "claude"}) {
			t.Errorf("%q: Terminal would see %q", folder, got)
		}
	}
}

func TestCleanFolder(t *testing.T) {
	dir := t.TempDir()
	if got, err := cleanFolder(dir + string(filepath.Separator)); err != nil || got != dir {
		t.Errorf("got %q, %v", got, err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "web-shop", ".", file, filepath.Join(dir, "gone"), `\\.\pipe\x`, `\\?\GLOBALROOT\x`, dir + "\x00"} {
		if got, err := cleanFolder(bad); err == nil {
			t.Errorf("%q was accepted as %q", bad, got)
		} else if bad != "" && strings.Contains(err.Error(), bad) && len(bad) > 1 {
			t.Errorf("the error repeats the folder: %v", err)
		}
	}
}

func TestOpenTerminalErrors(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{nil, "no program is set"},
		{[]string{"agentdeck-no-such-program", "{cwd}"}, "agentdeck-no-such-program was not found"},
		{[]string{os.Args[0], "cd {cwd}"}, "argument of its own"},
	} {
		if err := OpenTerminal(tc.argv, t.TempDir()); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.argv, err, tc.want)
		}
	}
}

func TestStartsInFolderWithoutMark(t *testing.T) {
	cwd := t.TempDir()
	_, _, dir, err := terminalCommand([]string{os.Args[0]}, cwd)
	if err != nil || dir != cwd {
		t.Errorf("got %q, %v", dir, err)
	}
	_, args, dir, err := terminalCommand([]string{os.Args[0], "{cwd}"}, cwd)
	if err != nil || dir != "" || args[1] != cwd {
		t.Errorf("got %q in %q, %v", args, dir, err)
	}
}
