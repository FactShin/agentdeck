package hookclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

const askInput = `{"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"npm test"}}`

// companion answers one connection with whatever reply returns, and hands the
// event to the test.
type companion struct {
	reply  func(wire.Event) string
	events chan wire.Event
}

func newCompanion(reply func(wire.Event) string) *companion {
	return &companion{reply: reply, events: make(chan wire.Event, 1)}
}

func (c *companion) dial(context.Context) (net.Conn, error) {
	hook, server := net.Pipe()
	go func() {
		defer server.Close()
		line, err := bufio.NewReader(server).ReadBytes('\n')
		if err != nil {
			return
		}
		var event wire.Event
		if json.Unmarshal(line, &event) != nil {
			return
		}
		c.events <- event
		if c.reply != nil {
			_, _ = io.WriteString(server, c.reply(event))
		}
	}()
	return hook, nil
}

func (c *companion) event(t *testing.T) wire.Event {
	t.Helper()
	select {
	case event := <-c.events:
		return event
	case <-time.After(time.Second):
		t.Fatal("no event arrived")
		return wire.Event{}
	}
}

func answer(decision string) func(wire.Event) string {
	return func(event wire.Event) string {
		return `{"v":1,"request_id":"` + event.Request.ID + `","decision":"` + decision + `"}` + "\n"
	}
}

func runHook(tool string, wait time.Duration, input []byte, dial func(context.Context) (net.Conn, error)) string {
	var out bytes.Buffer
	Run(tool, wait, bytes.NewReader(input), &out, dial, func() time.Time { return testTime }, noEnv)
	return out.String()
}

func TestDecisions(t *testing.T) {
	const (
		allow = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
		deny  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"The user declined this on the agentdeck pad."}}}`
	)
	tests := []struct {
		name  string
		reply func(wire.Event) string
		want  string
	}{
		{"allow", answer("allow"), allow},
		{"deny", answer("deny"), deny},
		{"no decision", answer(""), ""},
		{"closed", nil, ""},
		{"unknown decision", answer("always"), ""},
		{"other request", func(wire.Event) string {
			return `{"v":1,"request_id":"00000000000000000000000000000000","decision":"allow"}` + "\n"
		}, ""},
		{"no request", func(wire.Event) string { return `{"v":1,"decision":"allow"}` + "\n" }, ""},
		{"other version", func(e wire.Event) string {
			return strings.Replace(answer("allow")(e), `"v":1`, `"v":2`, 1)
		}, ""},
		{"unknown field", func(e wire.Event) string {
			return strings.Replace(answer("allow")(e), `"v":1`, `"v":1,"only_if":"x"`, 1)
		}, ""},
		{"cut off", func(e wire.Event) string { return strings.TrimSuffix(answer("allow")(e), "\n") }, ""},
		{"two on one line", func(e wire.Event) string {
			return strings.TrimSuffix(answer("allow")(e), "\n") + answer("deny")(e)
		}, ""},
		{"too long", func(e wire.Event) string { return strings.Repeat(" ", wire.MaxLine) + answer("allow")(e) }, ""},
		{"garbage", func(wire.Event) string { return "yes\n" }, ""},
	}
	for _, tool := range []string{"claude", "codex"} {
		for _, test := range tests {
			t.Run(tool+" "+test.name, func(t *testing.T) {
				c := newCompanion(test.reply)
				got := runHook(tool, 4*time.Second, hookInput(t, askInput), c.dial)
				if got != test.want {
					t.Errorf("printed %q, want %q", got, test.want)
				}
				if got != "" && !json.Valid([]byte(got)) {
					t.Error("the output is not valid JSON")
				}
			})
		}
	}
}

func TestRequestFields(t *testing.T) {
	c := newCompanion(answer(""))
	runHook("claude", 4*time.Second, hookInput(t, askInput), c.dial)
	first := c.event(t)
	if first.Request.WaitMS < 2500 || first.Request.WaitMS > 3000 {
		t.Errorf("wait_ms is %d, want just under 3000: a quarter is kept back", first.Request.WaitMS)
	}
	if len(first.Request.ID) != 32 {
		t.Errorf("the request id has %d characters", len(first.Request.ID))
	}
	c = newCompanion(answer(""))
	runHook("claude", 4*time.Second, hookInput(t, askInput), c.dial)
	if second := c.event(t); second.Request.ID == first.Request.ID {
		t.Error("two requests share an id")
	}
}

func TestMargin(t *testing.T) {
	if got := margin(590 * time.Second); got != 5*time.Second {
		t.Errorf("margin of 590s is %v", got)
	}
	if got := margin(4 * time.Second); got != time.Second {
		t.Errorf("margin of 4s is %v", got)
	}
}

func TestAllowIsIgnoredWhenAYesIsNotEnough(t *testing.T) {
	for _, name := range []string{"AskUserQuestion", "ExitPlanMode", "write_stdin"} {
		c := newCompanion(answer("allow"))
		input := hookInput(t, `{"hook_event_name":"PermissionRequest","tool_name":"`+name+`","tool_input":{}}`)
		if got := runHook("claude", time.Minute, input, c.dial); got != "" {
			t.Errorf("%s printed %q", name, got)
		}
		if event := c.event(t); event.Request.Answerable || event.Request.WaitMS > 1000 {
			t.Errorf("%s was offered to the pad: %+v", name, event.Request)
		}
	}
}

func TestStatusEventsPrintNothing(t *testing.T) {
	for _, name := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop", "SessionEnd"} {
		c := newCompanion(func(wire.Event) string { return `{"v":1,"decision":"allow"}` + "\n" })
		if got := runHook("claude", time.Minute, hookInput(t, `{"hook_event_name":"`+name+`"}`), c.dial); got != "" {
			t.Errorf("%s printed %q", name, got)
		}
		c.event(t)
	}
}

// within fails the test if f takes longer than limit.
func within(t *testing.T, limit time.Duration, f func()) {
	t.Helper()
	start := time.Now()
	f()
	if took := time.Since(start); took > limit {
		t.Errorf("took %v, want less than %v", took, limit)
	}
}

func TestBrokenConnections(t *testing.T) {
	stuck := func(ctx context.Context) (net.Conn, error) {
		time.Sleep(askDialTimeout + 200*time.Millisecond) // ignores the context
		return nil, errors.New("too late")
	}
	neverReads := func(context.Context) (net.Conn, error) {
		hook, _ := net.Pipe()
		return hook, nil
	}
	tests := []struct {
		name string
		dial func(context.Context) (net.Conn, error)
	}{
		{"refused", func(context.Context) (net.Conn, error) { return nil, errors.New("refused") }},
		{"no connection and no error", func(context.Context) (net.Conn, error) { return nil, nil }},
		{"panic", func(context.Context) (net.Conn, error) { panic("dial") }},
		{"stuck dial", stuck},
		{"companion never reads", neverReads},
		{"connection that panics", func(context.Context) (net.Conn, error) { return panicConn{}, nil }},
	}
	for _, test := range tests {
		for _, input := range []string{askInput, `{"hook_event_name":"Stop"}`} {
			limit := writeTimeout + 400*time.Millisecond
			if test.name == "stuck dial" {
				limit = dialTimeout + 150*time.Millisecond
				if input == askInput {
					limit = askDialTimeout + 150*time.Millisecond
				}
			}
			t.Run(test.name, func(t *testing.T) {
				within(t, limit, func() {
					if got := runHook("codex", time.Minute, hookInput(t, input), test.dial); got != "" {
						t.Errorf("printed %q", got)
					}
				})
			})
		}
	}
}

func TestLateConnectionIsClosed(t *testing.T) {
	closed := make(chan struct{})
	dial := func(ctx context.Context) (net.Conn, error) {
		<-ctx.Done()
		hook, server := net.Pipe()
		go func() {
			_, _ = server.Read(make([]byte, 1))
			close(closed)
		}()
		return hook, nil
	}
	runHook("claude", time.Minute, hookInput(t, `{"hook_event_name":"Stop"}`), dial)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Error("the connection was left open")
	}
}

type panicConn struct{ net.Conn }

func (panicConn) Write([]byte) (int, error)        { panic("write") }
func (panicConn) SetWriteDeadline(time.Time) error { return nil }
func (panicConn) Close() error                     { panic("close") }

func TestDeadline(t *testing.T) {
	c := newCompanion(func(wire.Event) string {
		time.Sleep(500 * time.Millisecond)
		return ""
	})
	within(t, 300*time.Millisecond, func() {
		if got := runHook("claude", 200*time.Millisecond, hookInput(t, askInput), c.dial); got != "" {
			t.Errorf("printed %q", got)
		}
	})
}

// bytewise answers one byte at a time, with a pause before each.
func bytewise(reply func(wire.Event) string, pause time.Duration) func(context.Context) (net.Conn, error) {
	return func(context.Context) (net.Conn, error) {
		hook, server := net.Pipe()
		go func() {
			defer server.Close()
			line, _ := bufio.NewReader(server).ReadBytes('\n')
			var event wire.Event
			if json.Unmarshal(line, &event) != nil {
				return
			}
			for _, b := range []byte(reply(event)) {
				time.Sleep(pause)
				if _, err := server.Write([]byte{b}); err != nil {
					return
				}
			}
		}()
		return hook, nil
	}
}

func TestReplyInSmallPieces(t *testing.T) {
	allow := answer("allow")
	if got := runHook("codex", time.Minute, hookInput(t, askInput), bytewise(allow, 0)); got != allowOutput {
		t.Errorf("a complete answer in small pieces printed %q", got)
	}
	// Every byte arrives in time, but the whole answer does not.
	within(t, time.Second, func() {
		if got := runHook("codex", 400*time.Millisecond, hookInput(t, askInput), bytewise(allow, 30*time.Millisecond)); got != "" {
			t.Errorf("printed %q after the deadline", got)
		}
	})
}

// freezing answers the first questions and then only accepts connections.
func freezing(healthy int32) (dial func(context.Context) (net.Conn, error), asked *atomic.Int32) {
	asked = new(atomic.Int32)
	return func(context.Context) (net.Conn, error) {
		hook, server := net.Pipe()
		go func() {
			line, _ := bufio.NewReader(server).ReadBytes('\n')
			if string(line) == statusQuestion && asked.Add(1) <= healthy {
				_, _ = io.WriteString(server, "{}\n")
			}
		}()
		return hook, nil
	}, asked
}

func TestFrozenCompanionIsGivenUp(t *testing.T) {
	const every, limit = 20 * time.Millisecond, 50 * time.Millisecond
	dial, asked := freezing(3)
	conn, _ := net.Pipe()
	defer conn.Close()
	defer watchForFreeze(conn, dial, every, limit)()
	within(t, 2*time.Second, func() {
		if got := receive(conn, "x", time.Now().Add(time.Minute)); got != wire.NoDecision {
			t.Errorf("got %q", got)
		}
	})
	if got := asked.Load(); got != 3+missesToEnd {
		t.Errorf("gave up after %d questions, want %d", got, 3+missesToEnd)
	}
}

func TestWorkingCompanionIsNotGivenUp(t *testing.T) {
	dial, asked := freezing(1_000)
	conn, _ := net.Pipe()
	defer conn.Close()
	stop := watchForFreeze(conn, dial, 10*time.Millisecond, time.Second)
	within(t, 2*time.Second, func() { receive(conn, "x", time.Now().Add(300*time.Millisecond)) })
	if asked.Load() < 3 {
		t.Errorf("asked %d times", asked.Load())
	}
	stop()
	time.Sleep(50 * time.Millisecond)
	before := asked.Load()
	time.Sleep(50 * time.Millisecond)
	if asked.Load() != before {
		t.Error("the questions go on after the end")
	}
}

func TestOnlyTheFirstReplyCounts(t *testing.T) {
	for first, want := range map[string]string{"allow": allowOutput, "deny": denyOutput, "": ""} {
		c := newCompanion(func(e wire.Event) string { return answer(first)(e) + answer("allow")(e) + answer("deny")(e) })
		if got := runHook("claude", 4*time.Second, hookInput(t, askInput), c.dial); got != want {
			t.Errorf("after %q first, printed %q", first, got)
		}
	}
}

func TestByteOrderMark(t *testing.T) {
	c := newCompanion(answer("allow"))
	if got := runHook("codex", 4*time.Second, append([]byte("\ufeff"), hookInput(t, askInput)...), c.dial); got != allowOutput {
		t.Errorf("printed %q", got)
	}
}

type badReader struct{ read func() (int, error) }

func (r badReader) Read([]byte) (int, error) { return r.read() }

func TestBadInputNeverConnects(t *testing.T) {
	dial := func(context.Context) (net.Conn, error) {
		t.Error("connected")
		return nil, errors.New("no")
	}
	readers := map[string]io.Reader{
		"empty":     strings.NewReader(""),
		"garbage":   strings.NewReader("\x00\x01{{{"),
		"deep":      strings.NewReader(strings.Repeat(`{"a":`, 100_000)),
		"too large": io.LimitReader(repeat('x'), maxInput+10),
		"error":     badReader{func() (int, error) { return 0, errors.New("broken") }},
		"panic":     badReader{func() (int, error) { panic("read") }},
	}
	for name, reader := range readers {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			Run("claude", time.Minute, reader, &out, dial, time.Now, noEnv)
			if out.Len() > 0 {
				t.Errorf("printed %q", out.String())
			}
		})
	}
}

type repeat byte

func (b repeat) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(b)
	}
	return len(p), nil
}

func TestInputAtTheLimitIsRead(t *testing.T) {
	start, end := `{"session_id":"`+sessionID+`","hook_event_name":"Stop","x":"`, `"}`
	filler := int64(maxInput - len(start) - len(end))
	input := io.MultiReader(strings.NewReader(start), io.LimitReader(repeat('x'), filler), strings.NewReader(end))
	c := newCompanion(nil)
	Run("claude", time.Minute, input, io.Discard, c.dial, time.Now, noEnv)
	c.event(t)
}

func TestInputThatNeverEnds(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	within(t, inputTimeout+500*time.Millisecond, func() {
		Run("claude", time.Minute, reader, io.Discard, nil, time.Now, noEnv)
	})
}

func TestMainIgnoresBadArguments(t *testing.T) {
	for _, args := range [][]string{
		nil, {"-wait"}, {"-wait", "x", "claude"}, {"-wait", "-1", "claude"}, {"-wait", "999999999999", "claude"},
		{"-unknown", "claude"}, {"-h"}, {"claude", "extra"}, {"other"},
	} {
		var out bytes.Buffer
		Main(args, bytes.NewReader(hookInput(t, askInput)), &out, noEnv)
		if out.Len() > 0 {
			t.Errorf("%q printed %q", args, out.String())
		}
	}
}

func TestSocketPath(t *testing.T) {
	dir := t.TempDir()
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	tests := []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"set by hand", map[string]string{"AGENTDECK_HOME": dir}, filepath.Join(dir, "run", "hook.sock")},
		{"home folder", map[string]string{"HOME": dir, "USERPROFILE": dir}, filepath.Join(dir, ".agentdeck", "run", "hook.sock")},
		{"relative", map[string]string{"AGENTDECK_HOME": "deck", "HOME": dir, "USERPROFILE": dir}, ""},
		{"nothing set", nil, ""},
	}
	for _, test := range tests {
		got, err := socketPath(env(test.values))
		if got != test.want || (err != nil) != (test.want == "") {
			t.Errorf("%s: got %q, %v", test.name, got, err)
		}
	}
}

// TestUnixSocket checks the real transport, including that an event survives
// the hook closing its end before the companion gets to it.
func TestUnixSocket(t *testing.T) {
	home, listener := listen(t)
	env := homeAt(home)

	Main([]string{"claude"}, bytes.NewReader(hookInput(t, `{"hook_event_name":"Stop"}`)), io.Discard, env)
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	line, err := io.ReadAll(conn)
	conn.Close()
	var event wire.Event
	if err != nil || json.Unmarshal(line, &event) != nil || event.Kind != wire.KindDone {
		t.Fatalf("got %q, %v", line, err)
	}

	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadBytes('\n')
		var event wire.Event
		if json.Unmarshal(line, &event) == nil {
			_, _ = io.WriteString(conn, answer("allow")(event))
		}
	}()
	var out bytes.Buffer
	Main([]string{"-wait", "10", "claude"}, bytes.NewReader(hookInput(t, askInput)), &out, env)
	if out.String() != allowOutput {
		t.Errorf("printed %q", out.String())
	}
}

// quote writes s as a JSON string.
func quote(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}
