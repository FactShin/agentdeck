//go:build !windows

package install

import (
	"os"
	"testing"

	"agentdeck/internal/wire"
)

func TestApplyKeepsTheMode(t *testing.T) {
	target := target(t, wire.Claude)
	path := write(t, target, `{"a": 1}`)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	change := applied(t, target)
	for _, name := range []string{path, change.Backup} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Errorf("%s has mode %v, want 0640", name, info.Mode().Perm())
		}
	}
}
