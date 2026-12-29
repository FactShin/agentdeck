package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"agentdeck/internal/wire"
)

// People move their settings folder to another drive with a junction. Go's
// EvalSymlinks can't follow one.
func TestSettingsBehindAJunction(t *testing.T) {
	target := target(t, wire.Claude)
	path, _ := target.Path()
	link, real := filepath.Dir(path), filepath.Join(t.TempDir(), "moved")
	if err := os.WriteFile(path, []byte(`{"a": 1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(link, real); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, real).CombinedOutput(); err != nil {
		t.Skipf("cannot make a junction here: %v %s", err, out)
	}
	applied(t, target)
	if read(t, filepath.Join(real, filepath.Base(path))) == `{"a": 1}` {
		t.Error("the settings did not change")
	}
}
