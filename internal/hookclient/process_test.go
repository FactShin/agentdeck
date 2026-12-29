package hookclient

import (
	"os"
	"testing"
)

func TestCodexProcess(t *testing.T) {
	type entry struct {
		parent int
		name   string
	}
	look := func(all map[int]entry) func(int) (int, string, bool) {
		return func(pid int) (int, string, bool) {
			e, ok := all[pid]
			return e.parent, e.name, ok
		}
	}
	for _, c := range []struct {
		name string
		all  map[int]entry
		want int
	}{
		{"behind a shell", map[int]entry{50: {40, "agentdeck-hook.exe"}, 40: {30, "powershell.exe"}, 30: {20, "Codex.exe"}, 20: {5, "node.exe"}}, 30},
		{"direct", map[int]entry{50: {30, "agentdeck-hook"}, 30: {20, "codex"}}, 30},
		{"nowhere", map[int]entry{50: {40, "agentdeck-hook"}, 40: {1, "sh"}}, 0},
		{"a similar name", map[int]entry{50: {40, "agentdeck-hook"}, 40: {1, "codex-helper"}}, 0},
		{"parent is gone", map[int]entry{50: {40, "agentdeck-hook"}}, 0},
		{"a circle", map[int]entry{50: {40, "a"}, 40: {50, "b"}}, 0},
		{"its own parent", map[int]entry{50: {50, "a"}}, 0},
	} {
		if got := codexProcess(50, look(c.all)); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestProcessesOnThisSystem(t *testing.T) {
	parent, name, ok := processes()(os.Getpid())
	if !ok || parent != os.Getppid() || name == "" {
		t.Errorf("this process: parent %d (want %d), name %q, found %v", parent, os.Getppid(), name, ok)
	}
	if _, _, ok := processes()(1 << 30); ok {
		t.Error("found a process that does not exist")
	}
}
