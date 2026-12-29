package install

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// applyVariable makes the test program install and remove without end in the
// folder it names.
const applyVariable = "AGENTDECK_TEST_APPLY"

func applyForever(dir string) {
	target := Target{Tool: wire.Claude, Dir: dir, ClaudeVersion: newClaude}
	for {
		if change, err := Plan(target, exeIn("bin")); err == nil {
			_ = Apply(change)
		}
		if change, err := Remove(target); err == nil {
			_ = Apply(change)
		}
	}
}

// TestKilledWhileWriting ends the program at random moments. The settings must
// be the old or the new ones every time, and the next run must work.
func TestKilledWhileWriting(t *testing.T) {
	target := target(t, wire.Claude)
	before := "{\n  \"model\": \"opus\",\n  \"x\": \"" + strings.Repeat("filler ", 20_000) + "\"\n}\n"
	path := write(t, target, before)
	after := string(install(t, wire.Claude, before, exeIn("bin")).After())

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for range 15 {
		cmd := exec.Command(self)
		cmd.Env = append(os.Environ(), applyVariable+"="+filepath.Dir(path))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(40+rand.IntN(80)) * time.Millisecond)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		switch now := read(t, path); now {
		case before:
			seen["old"]++
		case after:
			seen["new"]++
		default:
			t.Fatalf("the file is damaged, %d bytes are left", len(now))
		}
	}
	t.Logf("found %v and %d files", seen, len(files(t, path)))

	applied(t, target)
	if read(t, path) != after {
		t.Error("the next run did not finish the job")
	}
}

// A file that is busy may be busy because someone is saving it.
func TestChangeWhileTheFileIsBusy(t *testing.T) {
	target := target(t, wire.Claude)
	path := write(t, target, `{"a": 1}`)
	change, err := Plan(target, exeIn("bin"))
	if err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	busy, release := lockForSaving(t, path)
	go func() {
		// The new content is written and waits to be moved into place.
		for {
			if ready, _ := filepath.Glob(path + ".agentdeck-*.tmp"); len(ready) > 0 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		time.Sleep(80 * time.Millisecond)
		_, err := busy.WriteAt([]byte(`{"a": 2}`), 0)
		release()
		saved <- err
	}()
	applyErr := Apply(change)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if applyErr == nil {
		t.Error("the change was applied")
	}
	if got := read(t, path); got != `{"a": 2}` {
		t.Errorf("the other program's change is lost, the file holds\n%s", got)
	}
}

func TestHooksTwiceBehindAnotherRepeatedKey(t *testing.T) {
	const content = `{"a": 1, "a": 2, "hooks": {}, "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "beep"}]}]}}`
	if _, err := load([]byte(content)); err == nil {
		t.Error("the file was accepted, and the first of the two would be edited, which nobody reads")
	}
}

// The user can hang something of their own onto our command.
func TestOurProgramWithSomethingElse(t *testing.T) {
	for _, command := range []string{
		"/opt/agentdeck-hook claude && notify-send done",
		"/opt/agentdeck-hook claude; beep",
		"/opt/agentdeck-hook claude | tee log",
		"/opt/agentdeck-hook claude\nbeep",
		"/opt/agentdeck-hook $(beep) claude",
	} {
		content := `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": ` + quoted(command) + `}]}]}}`
		for _, change := range []Change{
			install(t, wire.Claude, content, exeIn("bin")),
			uninstall(t, wire.Claude, content),
		} {
			if !strings.Contains(string(change.After()), quoted(command)) {
				t.Errorf("%q is gone", command)
			}
			if len(change.Notes) != 1 || !strings.Contains(change.Notes[0], "Stop") {
				t.Errorf("%q: the user is not told: %q", command, change.Notes)
			}
		}
	}
}
