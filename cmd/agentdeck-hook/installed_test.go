package main

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/install"
	"agentdeck/internal/wire"
)

// installedCommand returns how the tool starts our hook for an event: directly
// for Claude Code, and through the shell for Codex. The program runs from a
// folder that needs quoting.
func installedCommand(t *testing.T, tool wire.Tool, event string) func() *exec.Cmd {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "it's my tools", filepath.Base(program))
	if err := os.Mkdir(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, content, 0o700); err != nil {
		t.Fatal(err)
	}
	change, err := install.Plan(install.Target{Tool: tool, Dir: t.TempDir(), ClaudeVersion: "2.1.358"}, exe)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command        string   `json:"command"`
				CommandWindows string   `json:"commandWindows"`
				Args           []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(change.After(), &settings); err != nil {
		t.Fatal(err)
	}
	handler := settings.Hooks[event][0].Hooks[0]
	return func() *exec.Cmd {
		switch {
		case tool == wire.Claude:
			return exec.Command(handler.Command, handler.Args...)
		case runtime.GOOS == "windows":
			// Codex 0.178.0 adds these lines, see command_runner.rs.
			line := handler.CommandWindows + "\nif ($?) { exit 0 }\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\nexit 1"
			return withoutWindow(exec.Command("powershell", "-NoProfile", "-Command", line))
		default:
			return exec.Command("sh", "-c", handler.Command)
		}
	}
}

// decision reads the output the way Codex does: one object, and no field that
// it does not know.
func decision(t *testing.T, out string) string {
	t.Helper()
	if strings.TrimSpace(out) == "" {
		return ""
	}
	decoder := json.NewDecoder(strings.NewReader(out))
	decoder.DisallowUnknownFields()
	var answer struct {
		HookSpecificOutput struct {
			HookEventName string `json:"hookEventName"`
			Decision      struct {
				Behavior string `json:"behavior"`
				Message  string `json:"message"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := decoder.Decode(&answer); err != nil {
		t.Fatalf("the output cannot be read: %v\n%q", err, out)
	}
	if decoder.More() {
		t.Errorf("there is something after the answer: %q", out)
	}
	got := answer.HookSpecificOutput
	if got.HookEventName != "PermissionRequest" || (got.Decision.Behavior == "deny") != (got.Decision.Message != "") {
		t.Errorf("wrong fields in %q", out)
	}
	return got.Decision.Behavior
}

func TestInstalledCommands(t *testing.T) {
	const line = `git commit -m "Größe 界 😀" && echo 'it''s "done" $HOME'`
	input, err := json.Marshal(map[string]any{
		"session_id":      session,
		"hook_event_name": "PermissionRequest",
		"cwd":             "/home/you/web-shop",
		"tool_name":       "Bash",
		// A long text checks that the shell passes on all of it.
		"tool_input": map[string]any{"command": line, "description": strings.Repeat("é", 200_000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []wire.Tool{wire.Claude, wire.Codex} {
		t.Run(string(tool), func(t *testing.T) {
			t.Parallel()
			command := installedCommand(t, tool, "PermissionRequest")
			for _, want := range []string{"allow", "deny", ""} {
				got := make(chan wire.Event, 5)
				home, events := companionConn(t, func(conn net.Conn, event wire.Event) {
					got <- event
					_, _ = conn.Write([]byte(decide(want)(event.Request.ID)))
				})
				out, _ := untilArrived(t, events, func() string {
					return start(t, command(), home, strings.NewReader(string(input)))
				})
				if answer := decision(t, out); answer != want {
					t.Errorf("the tool reads %q, want %q", answer, want)
				}
				event := <-got
				if event.Tool != tool || event.Request.Detail != line || !event.Request.Answerable {
					t.Errorf("the companion got %+v", event.Request)
				}
			}
		})
	}
}

// A tool that starts a hook which is no longer there must not take that as a
// refusal. Codex does so for exit code 2.
func TestMissingProgramThroughTheShell(t *testing.T) {
	cmd := installedCommand(t, wire.Codex, "PermissionRequest")()
	for i, arg := range cmd.Args {
		cmd.Args[i] = strings.ReplaceAll(arg, " my tools", " my gone tools")
	}
	cmd.Stdin = strings.NewReader(askInput)
	out, err := cmd.Output()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() == 2 || len(out) > 0 {
		t.Errorf("ended with %v and printed %q", err, out)
	}
}

// A companion that is stopped in a debugger still has its socket open, so the
// system accepts the connection for it.
func TestFrozenCompanion(t *testing.T) {
	home, _ := listen(t)
	status := `{"session_id":"` + session + `","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`
	for _, test := range []struct {
		name, input string
		limit       time.Duration
	}{
		{"status", status, time.Second},
		{"request", askInput, 3 * time.Second},
		{"request the pad cannot answer", strings.Replace(askInput, `"npm test"`, `"a","command":"b"`, 1), 3 * time.Second},
	} {
		began := time.Now()
		if out := hook(t, home, strings.NewReader(test.input), "-wait", "1", "codex"); out != "" {
			t.Errorf("%s: printed %q", test.name, out)
		}
		if took := time.Since(began); took > test.limit {
			t.Errorf("%s: took %v", test.name, took)
		}
	}
}

func TestReplyOneByteAtATime(t *testing.T) {
	send := func(pause time.Duration) func(net.Conn, wire.Event) {
		return func(conn net.Conn, event wire.Event) {
			for _, b := range []byte(decide("allow")(event.Request.ID)) {
				time.Sleep(pause)
				if _, err := conn.Write([]byte{b}); err != nil {
					return
				}
			}
		}
	}
	home, events := companionConn(t, send(time.Millisecond))
	if out, _ := ask(t, home, events, "-wait", "20", "claude"); decision(t, out) != "allow" {
		t.Errorf("a slow but complete answer printed %q", out)
	}
	home, events = companionConn(t, send(50*time.Millisecond))
	out, took := ask(t, home, events, "-wait", "1", "claude")
	if out != "" || took > 3*time.Second {
		t.Errorf("printed %q after %v", out, took)
	}
}
