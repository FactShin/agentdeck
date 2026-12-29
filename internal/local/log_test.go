package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

func openLog(t *testing.T) (*SessionLog, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "h")
	l, err := OpenSessionLog(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, filepath.Join(home, "log", "agentdeck.log")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLogLines(t *testing.T) {
	l, path := openLog(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.FixedZone("", 3600))
	for _, e := range []LogEntry{
		{At: at, Tool: wire.Claude, Session: "00000000-0000-4000-8000-000000000001", Folder: "web-shop", State: engine.StateWorking},
		{At: at, Computer: "laptop", Tool: wire.Codex, Session: "short", Folder: `C:\Users\you\api-server`, State: engine.StateAsking},
		{At: at, Computer: "a\tb\nc", Tool: "x\r", Session: "\n\n", Folder: "/home/you/notes\napp", State: 'Z'},
	} {
		if err := l.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	want := "2026-01-02T02:04:05Z\tthis computer\tclaude\t00000001\tweb-shop\tworking\n" +
		"2026-01-02T02:04:05Z\tlaptop\tcodex\tshort\tapi-server\tasking\n" +
		"2026-01-02T02:04:05Z\ta?b?c\tx?\t??\tnotes?app\tunknown\n"
	if got := readFile(t, path); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func TestLogRotates(t *testing.T) {
	l, path := openLog(t)
	entry := LogEntry{Tool: wire.Claude, Session: "00000000", Folder: "web-shop", State: engine.StateDone}
	line := entry.line()
	l.max = int64(3 * len(line))
	for range 8 {
		if err := l.Write(entry); err != nil {
			t.Fatal(err)
		}
	}
	if got := readFile(t, path); got != strings.Repeat(line, 2) {
		t.Errorf("the new file holds %q", got)
	}
	if got := readFile(t, path+".1"); got != strings.Repeat(line, 3) {
		t.Errorf("the old file holds %q", got)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 2 {
		t.Errorf("found %d files, %v", len(files), err)
	}

	// Reopening goes on in the same file.
	l.Close()
	if err := l.Write(entry); err == nil {
		t.Error("a closed log took a line")
	}
	again, err := OpenSessionLog(filepath.Dir(filepath.Dir(path)))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if err := again.Write(entry); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != strings.Repeat(line, 3) {
		t.Errorf("after reopening the file holds %q", got)
	}
}
