package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agentdeck/internal/local"
	"agentdeck/internal/wire"
)

const session = "00000000-0000-4000-8000-000000000001"

const askInput = `{"session_id":"` + session + `","hook_event_name":"PermissionRequest","cwd":"/home/you/web-shop","tool_name":"Bash","tool_input":{"command":"npm test"}}`

// program is the built agentdeck-hook.
var program string

func TestMain(m *testing.M) { os.Exit(run(m)) }

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "deck")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer removeProgram(dir)
	program = filepath.Join(dir, "agentdeck-hook")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if out, err := exec.Command("go", "build", "-ldflags=-s -w", "-o", program, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		return 1
	}
	// Windows checks a new program for viruses before its first start. That
	// would count as the program's own time in the tests that measure it.
	first := exec.Command(program, "claude")
	first.Env = append(os.Environ(), "AGENTDECK_HOME="+dir)
	if err := first.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "first start: %v\n", err)
		return 1
	}
	return m.Run()
}

// removeProgram tries for a while, because Windows can keep the file of a
// program busy for a moment after it has ended.
func removeProgram(dir string) {
	for range 40 {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "could not remove", dir)
}

// hook starts the program and returns what it printed. It fails the test
// unless the program ends with 0 and an empty stderr.
func hook(t *testing.T, home string, stdin io.Reader, args ...string) string {
	t.Helper()
	return start(t, exec.Command(program, args...), home, stdin)
}

func start(t *testing.T, cmd *exec.Cmd, home string, stdin io.Reader) string {
	t.Helper()
	cmd.Env = append(os.Environ(), "AGENTDECK_HOME="+home)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Errorf("did not end with 0: %v", err)
	}
	if stderr.Len() > 0 {
		t.Errorf("wrote to stderr: %q", stderr.String())
	}
	return stdout.String()
}

// companion listens the way the real one does and answers with reply. A nil
// reply closes the connection as soon as the event has arrived. Events counts
// what has arrived.
func companion(t *testing.T, reply func(id string) string) (home string, events *atomic.Int32) {
	t.Helper()
	return companionConn(t, func(conn net.Conn, event wire.Event) {
		if reply != nil && event.Request != nil {
			_, _ = io.WriteString(conn, reply(event.Request.ID))
		}
	})
}

// companionConn is companion for tests that need the event or the connection.
func companionConn(t *testing.T, reply func(net.Conn, wire.Event)) (home string, events *atomic.Int32) {
	t.Helper()
	events = new(atomic.Int32)
	home, listener := listen(t)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadBytes('\n')
			var event wire.Event
			if json.Unmarshal(line, &event) == nil {
				events.Add(1)
				reply(conn, event)
			}
			conn.Close()
		}
	}()
	return home, events
}

// listen opens the companion's socket in a new agentdeck folder.
func listen(t *testing.T) (home string, listener net.Listener) {
	t.Helper()
	folder, err := os.MkdirTemp("", "deck") // t.TempDir is too long for a socket path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	home = filepath.Join(folder, "h")
	if err := local.EnsurePrivate(home); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err = net.Listen("unix", filepath.Join(home, "run", "hook.sock"))
	if err != nil {
		t.Skipf("no Unix sockets here: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	return home, listener
}

// ask runs the program with a permission request.
func ask(t *testing.T, home string, events *atomic.Int32, args ...string) (out string, took time.Duration) {
	t.Helper()
	return untilArrived(t, events, func() string { return hook(t, home, strings.NewReader(askInput), args...) })
}

// untilArrived repeats run until its event has reached the companion. On a busy
// machine connecting can take longer than the program is allowed to try, and
// then it rightly prints nothing. Once the event has arrived there is no second
// try, so a lost answer still fails the test.
func untilArrived(t *testing.T, events *atomic.Int32, run func() string) (out string, took time.Duration) {
	t.Helper()
	for try := 1; try <= 5; try++ {
		before, start := events.Load(), time.Now()
		out, took = run(), time.Since(start)
		if events.Load() > before {
			return out, took
		}
		t.Logf("try %d did not reach the companion within %v", try, took)
		if out != "" {
			t.Errorf("printed %q without an answer", out)
		}
	}
	t.Fatal("the event never reached the companion")
	return "", 0
}

func decide(decision string) func(string) string {
	return func(id string) string {
		return `{"v":1,"request_id":"` + id + `","decision":"` + decision + `"}` + "\n"
	}
}

func TestGarbageIsSilent(t *testing.T) {
	inputs := map[string]string{
		"empty":           "",
		"text":            "hello",
		"bytes":           "\x00\xff\xfe\x01",
		"half":            askInput[:len(askInput)-9],
		"twice":           askInput + askInput,
		"list":            "[]",
		"null":            "null",
		"wrong types":     `{"session_id":{},"hook_event_name":[],"tool_name":1,"tool_input":"x"}`,
		"odd request":     `{"session_id":"` + session + `","hook_event_name":"PermissionRequest","tool_name":[],"tool_input":7}`,
		"odd edit":        `{"session_id":"` + session + `","hook_event_name":"PermissionRequest","tool_name":"MultiEdit","tool_input":{"file_path":"a","edits":[null,1]}}`,
		"odd patch":       `{"session_id":"` + session + `","hook_event_name":"PermissionRequest","tool_name":"apply_patch","tool_input":{"command":"*** Move to: x"}}`,
		"odd tasks":       `{"session_id":"` + session + `","hook_event_name":"Stop","background_tasks":[null,[],"x",{"type":1}]}`,
		"unknown event":   `{"session_id":"` + session + `","hook_event_name":"Later"}`,
		"very deep":       strings.Repeat("[", 200_000),
		"deep tool input": `{"session_id":"` + session + `","hook_event_name":"PermissionRequest","tool_name":"x","tool_input":` + strings.Repeat("[", 9000) + strings.Repeat("]", 9000) + `}`,
		"17 MB":           `{"session_id":"` + strings.Repeat("x", 17<<20) + `"}`,
	}
	home, _ := companion(t, nil)
	for name, input := range inputs {
		for _, tool := range []string{"claude", "codex"} {
			t.Run(tool+" "+name, func(t *testing.T) {
				t.Parallel()
				if out := hook(t, home, strings.NewReader(input), "-wait", "2", tool); out != "" {
					t.Errorf("printed %q", out)
				}
			})
		}
	}
}

func TestBadArgumentsAreSilent(t *testing.T) {
	home, _ := companion(t, decide("allow"))
	for _, args := range [][]string{
		{}, {""}, {"-h"}, {"--help"}, {"-wait"}, {"-wait", "soon", "claude"}, {"-wait", "-5", "claude"},
		{"-wait", "99999999999999999999", "claude"}, {"-nonsense"}, {"claude", "codex"}, {"gemini"},
	} {
		if out := hook(t, home, strings.NewReader(askInput), args...); out != "" {
			t.Errorf("%q printed %q", args, out)
		}
	}
}

func TestWithoutStdin(t *testing.T) {
	home, _ := companion(t, decide("allow"))
	if out := hook(t, home, nil, "claude"); out != "" {
		t.Errorf("printed %q", out)
	}
}

func TestDecisions(t *testing.T) {
	const (
		allow = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
		deny  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"The user declined this on the agentdeck pad."}}}`
	)
	tests := []struct {
		name  string
		reply func(string) string
		want  string
	}{
		{"allow", decide("allow"), allow},
		{"deny", decide("deny"), deny},
		{"no decision", decide(""), ""},
		{"companion crashes", nil, ""},
		{"companion crashes halfway", func(string) string { return `{"v":1,"requ` }, ""},
		{"wrong request", func(string) string { return decide("allow")("00000000000000000000000000000000") }, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			home, events := companion(t, test.reply)
			for _, tool := range []string{"claude", "codex"} {
				if out, _ := ask(t, home, events, "-wait", "20", tool); out != test.want {
					t.Errorf("%s printed %q, want %q", tool, out, test.want)
				}
			}
		})
	}
}

func TestCompanionThatNeverAnswers(t *testing.T) {
	release := make(chan struct{})
	home, events := companion(t, func(string) string { <-release; return "" })
	defer close(release)
	out, took := ask(t, home, events, "-wait", "1", "codex")
	if out != "" {
		t.Errorf("printed %q", out)
	}
	// The exact limit is tested in hookclient. Starting a process adds to it.
	if took < 600*time.Millisecond || took > 5*time.Second {
		t.Errorf("waited %v, want a little over 750ms", took)
	}
}

func TestClosedStdout(t *testing.T) {
	home, _ := companion(t, decide("allow"))
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	defer writer.Close()
	cmd := exec.Command(program, "-wait", "20", "claude")
	cmd.Env = append(os.Environ(), "AGENTDECK_HOME="+home)
	cmd.Stdin = strings.NewReader(askInput)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = writer, &stderr
	if err := cmd.Run(); err != nil || stderr.Len() > 0 {
		t.Errorf("ended with %v and %q on stderr", err, stderr.String())
	}
}

// BenchmarkColdStart measures the whole life of the program for the most
// common call: a status event while no companion runs.
func BenchmarkColdStart(b *testing.B) {
	home := b.TempDir()
	input := `{"session_id":"` + session + `","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`
	for b.Loop() {
		cmd := exec.Command(program, "claude")
		cmd.Env = append(os.Environ(), "AGENTDECK_HOME="+home)
		cmd.Stdin = strings.NewReader(input)
		if err := cmd.Run(); err != nil {
			b.Fatal(err)
		}
	}
}
