//go:build !windows

package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenTerminalStartsTheProgram(t *testing.T) {
	parent := t.TempDir()
	cwd := filepath.Join(parent, "a; $(touch x) `id` 'q'")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(parent, "report")
	t.Setenv(helperEnv, report)
	if err := OpenTerminal([]string{os.Args[0], "--dir={cwd}", "last"}, cwd); err != nil {
		t.Fatal(err)
	}
	if got := readReport(t, report); !slices.Equal(got.Args, []string{"--dir=" + cwd, "last"}) {
		t.Errorf("got %q", got.Args)
	}
}
