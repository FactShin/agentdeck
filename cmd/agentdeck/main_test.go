package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogStartsAgainWhenItIsLarge(t *testing.T) {
	home := t.TempDir()
	l, err := openLog(home)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.max = 100
	for i := range 25 {
		if _, err := l.Write([]byte(strings.Repeat(string(rune('a'+i)), 29) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"companion.log": "y", "companion.log.old": "vwx"} {
		b, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		for _, line := range strings.Fields(string(b)) {
			got.WriteString(line[:1])
		}
		if got.String() != want {
			t.Errorf("%s holds the lines %q, want %q", name, got.String(), want)
		}
	}
}

// stuck is a console with text selected in it.
type stuck struct{ release chan struct{} }

func (s stuck) Write(b []byte) (int, error) { <-s.release; return len(b), nil }

func TestStuckConsoleStopsNothing(t *testing.T) {
	s := stuck{make(chan struct{})}
	defer close(s.release)
	p := newPatient(s)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			p.Write([]byte("a line\n"))
		}
		p.Close()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("writing waits for the console")
	}
}

func TestLastLinesReachTheConsole(t *testing.T) {
	var got strings.Builder
	p := newPatient(&got)
	p.Write([]byte("one\n"))
	p.Write([]byte("two\n"))
	p.Close()
	if got.String() != "one\ntwo\n" {
		t.Errorf("got %q", got.String())
	}
}

func TestStartCommand(t *testing.T) {
	for _, tt := range []struct{ system, exe, want string }{
		{"windows", `C:\Users\you\.agentdeck\bin\agentdeck.exe`, `  C:\Users\you\.agentdeck\bin\agentdeck.exe run`},
		{"windows", `C:\it's mine\agentdeck.exe`, "  In PowerShell:  & 'C:\\it''s mine\\agentdeck.exe' run\n  In cmd:         \"C:\\it's mine\\agentdeck.exe\" run"},
		{"linux", "/home/you/.agentdeck/bin/agentdeck", "  /home/you/.agentdeck/bin/agentdeck run"},
		{"darwin", "/tmp/it's mine/agentdeck", `  '/tmp/it'\''s mine/agentdeck' run`},
	} {
		if got := startCommand(tt.system, tt.exe); got != tt.want {
			t.Errorf("got\n%s\nwant\n%s", got, tt.want)
		}
	}
}
