package desktop

import (
	"os"
	"os/exec"
	"slices"
	"testing"
)

func TestAncestors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		procs map[uint32]processInfo
		want  []uint32
	}{
		{"to the top", map[uint32]processInfo{
			30: {20, 300, "claude.exe"}, 20: {10, 200, "pwsh.exe"}, 10: {4, 100, "WindowsTerminal.exe"},
		}, []uint32{30, 20, 10}},
		{"a reused process id", map[uint32]processInfo{
			30: {20, 300, "claude.exe"}, 20: {10, 301, "notes.exe"}, 10: {4, 100, "x.exe"},
		}, []uint32{30}},
		{"started in the same moment", map[uint32]processInfo{
			30: {20, 300, "claude.exe"}, 20: {4, 300, "cmd.exe"},
		}, []uint32{30, 20}},
		{"Explorer is not a terminal", map[uint32]processInfo{
			30: {20, 300, "claude.exe"}, 20: {10, 200, "Explorer.EXE"}, 10: {4, 100, "x.exe"},
		}, []uint32{30}},
		{"unknown process", nil, nil},
	} {
		look := func(pid uint32) (processInfo, bool) { p, ok := tc.procs[pid]; return p, ok }
		if got := ancestors(30, look); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	loop := func(uint32) (processInfo, bool) { return processInfo{parent: 30}, true }
	if got := ancestors(30, loop); len(got) != maxAncestors {
		t.Errorf("a loop gave %d processes", len(got))
	}
}

func TestAlive(t *testing.T) {
	if !Alive(os.Getpid()) {
		t.Error("this process is not alive")
	}
	for _, unknown := range []int{0, -1} {
		if !Alive(unknown) {
			t.Errorf("process id %d has to count as alive", unknown)
		}
	}
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), helperEnv+"="+t.TempDir()+"/report")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	// child still holds the process open here, so its id can't be reused.
	if Alive(child.Process.Pid) {
		t.Error("a process that ended counts as alive")
	}
}

func TestChord(t *testing.T) {
	for want, c := range map[string]Chord{
		"Ctrl+Alt+Shift+F24": FocusChord,
		"Win+K":              {ModWin, 'K'},
		"Ctrl+F13":           {ModCtrl, 0x7c},
		"Alt+7":              {ModAlt, '7'},
	} {
		if got := c.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if err := c.check(); err != nil {
			t.Error(err)
		}
	}
	for _, c := range []Chord{{ModCtrl, keyF12}, {0, 'A'}, {ModCtrl, 0x03}, {0x100, 'A'}} {
		if c.check() == nil {
			t.Errorf("%s was accepted", c)
		}
	}
}
