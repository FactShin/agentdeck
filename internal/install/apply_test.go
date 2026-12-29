package install

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"agentdeck/internal/wire"
)

func applied(t *testing.T, target Target) Change {
	t.Helper()
	change, err := Plan(target, exeIn("bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(change); err != nil {
		t.Fatal(err)
	}
	return change
}

func TestApplyKeepsABackup(t *testing.T) {
	const content = "\ufeff{\r\n\t\"a\": 1.50\r\n}"
	target := target(t, wire.Claude)
	path := write(t, target, content)
	first := applied(t, target)
	if read(t, first.Backup) != content || read(t, path) != string(first.After()) || len(files(t, path)) != 2 {
		t.Fatalf("unexpected files: %v", files(t, path))
	}

	second := applied(t, target)
	if !second.Empty() || len(files(t, path)) != 2 {
		t.Errorf("a second install wrote something: %v", files(t, path))
	}

	// Both changes may fall into the same second, so the names must differ.
	change, err := Remove(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(change); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != content {
		t.Errorf("after removing: %q", read(t, path))
	}
	if change.Backup == first.Backup || read(t, change.Backup) != string(first.After()) {
		t.Error("the second backup is wrong")
	}
}

func TestApplyCreatesAMissingFile(t *testing.T) {
	for _, tool := range tools {
		target := Target{Tool: tool, Dir: filepath.Join(t.TempDir(), "not", "there")}
		change := applied(t, target)
		if change.Backup != "" {
			t.Error("a backup is announced for a file that does not exist")
		}
		if !json.Valid([]byte(read(t, change.Path))) || len(files(t, change.Path)) != 1 {
			t.Errorf("unexpected files: %v", files(t, change.Path))
		}
	}
}

func TestFailedWriteLeavesNothingBehind(t *testing.T) {
	target := target(t, wire.Claude)
	path := write(t, target, `{"a": 1}`)
	change, err := Plan(target, exeIn("bin"))
	if err != nil {
		t.Fatal(err)
	}
	change.file = filepath.Join(filepath.Dir(path), "gone", "settings.json")
	change.exists = false
	change.before = nil
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "gone"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Apply(change); err == nil {
		t.Error("writing below a plain file worked")
	}
	if read(t, path) != `{"a": 1}` || len(files(t, path)) != 2 {
		t.Errorf("found files %v", files(t, path))
	}
}

func TestNothingIsWrittenOverSomeoneElsesChange(t *testing.T) {
	target := target(t, wire.Claude)
	path := write(t, target, `{"a": 1}`)
	change, err := Plan(target, exeIn("bin"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, target, `{"a": 2}`)
	if err := Apply(change); err == nil {
		t.Error("the change was applied")
	}
	if read(t, path) != `{"a": 2}` || len(files(t, path)) != 1 {
		t.Errorf("found %q, files %v", read(t, path), files(t, path))
	}
}

func TestLinksStayLinks(t *testing.T) {
	target := target(t, wire.Claude)
	path, _ := target.Path()
	real := filepath.Join(t.TempDir(), "claude.json")
	if err := os.WriteFile(real, []byte(`{"a": 1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Skipf("cannot make links here: %v", err)
	}
	change := applied(t, target)
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	if read(t, real) == `{"a": 1}` {
		t.Error("the real file did not change")
	}
	if filepath.Dir(change.Backup) != filepath.Dir(path) || len(files(t, real)) != 1 {
		t.Error("the backup is not in the settings folder")
	}

	if err := os.Remove(real); err != nil {
		t.Fatal(err)
	}
	if _, err := Plan(target, exeIn("bin")); err == nil {
		t.Error("a link to nowhere was accepted")
	}
}
