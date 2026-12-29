package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

const patience = 10 * time.Second // only ever used up by a failing test

// Tests that open a socket have short names, because t.TempDir puts the name
// in the path and a socket path has to stay short.
func newHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "h")
	if _, err := SocketPath(home); err != nil {
		t.Fatal(err)
	}
	return home
}

type asked struct {
	ev     wire.Event
	answer func(wire.Decision)
	gone   *atomic.Int32
	left   chan struct{} // closed by the first gone
}

type fakeHandler struct {
	events chan wire.Event
	asks   chan asked
	status any
	stop   func()
}

func newFakeHandler() *fakeHandler {
	return &fakeHandler{events: make(chan wire.Event, 200), asks: make(chan asked, 200)}
}

func (h *fakeHandler) Event(ev wire.Event) { h.events <- ev }
func (h *fakeHandler) Status() any         { return h.status }
func (h *fakeHandler) Stop()               { h.stop() }
func (h *fakeHandler) Ask(ev wire.Event, answer func(wire.Decision)) func() {
	a := asked{ev, answer, new(atomic.Int32), make(chan struct{})}
	h.asks <- a
	return func() {
		if a.gone.Add(1) == 1 {
			close(a.left)
		}
	}
}

// start runs s until the test ends, or until the returned stop is called.
func start(t *testing.T, s *server, home string) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.run(ctx, home) }()
	waitFor(t, "the socket", func() bool {
		select {
		case err := <-done:
			t.Fatalf("the server stopped: %v", err)
		default:
		}
		_, err := Status(ctx, home)
		return !errors.Is(err, ErrNotRunning)
	})
	stop = sync.OnceFunc(func() {
		cancel()
		if err := receive(t, "the server to stop", done); err != nil {
			t.Errorf("the server stopped with: %v", err)
		}
	})
	t.Cleanup(stop)
	return stop
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("gave up waiting for %s", what)
		}
	}
}

func receive[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(patience):
		t.Fatalf("gave up waiting for %s", what)
		panic("unreachable")
	}
}

func dial(t *testing.T, home string) net.Conn {
	t.Helper()
	path, err := SocketPath(home)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(patience))
	t.Cleanup(func() { conn.Close() })
	return conn
}

func write(t *testing.T, conn net.Conn, v any) {
	t.Helper()
	line, err := wire.Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(line); err != nil {
		t.Fatal(err)
	}
}

func readReply(t *testing.T, conn net.Conn) wire.Reply {
	t.Helper()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("no reply: %v", err)
	}
	var r wire.Reply
	if err := json.Unmarshal(line, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// wantClosed checks that the other side closed the connection without a word.
func wantClosed(t *testing.T, conn net.Conn) {
	t.Helper()
	got, err := io.ReadAll(conn)
	if len(got) > 0 {
		t.Errorf("got a reply: %q", got)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("the connection stayed open")
	}
}

func event(n int) wire.Event {
	return wire.Event{
		V: wire.Version, Tool: wire.Claude, Kind: wire.KindWorking,
		Session: fmt.Sprintf("00000000-0000-4000-8000-%012d", n),
	}
}

func ask(n int) wire.Event {
	ev := event(n)
	ev.Kind = wire.KindAsk
	ev.Request = &wire.Request{ID: fmt.Sprintf("%016d", n), ToolName: "Bash", Detail: "go test ./...", Answerable: true, WaitMS: 1000}
	return ev
}

func TestEvent(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)

	conn := dial(t, home)
	write(t, conn, event(1))
	if got := receive(t, "the event", h.events); got != event(1) {
		t.Errorf("got %+v", got)
	}
	wantClosed(t, conn)

	// A hook may be gone before the companion reads its line.
	conn = dial(t, home)
	write(t, conn, event(2))
	conn.Close()
	if got := receive(t, "the second event", h.events); got != event(2) {
		t.Errorf("got %+v", got)
	}
}

func TestAskAnswered(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)

	conn := dial(t, home)
	write(t, conn, ask(1))
	a := receive(t, "the request", h.asks)
	if a.ev.Request.ID != ask(1).Request.ID {
		t.Errorf("got request %q", a.ev.Request.ID)
	}
	a.answer(wire.Allow)
	a.answer(wire.Deny)
	reply := readReply(t, conn)
	if got := reply.AnswerFor(ask(1).Request.ID); got != wire.Allow {
		t.Errorf("got %+v, want the first answer", reply)
	}
	wantClosed(t, conn)
	a.answer(wire.Deny)
	if n := a.gone.Load(); n != 0 {
		t.Errorf("gone was called %d times for an answered request", n)
	}
}

// immediate answers inside Ask and has nothing to do when the hook leaves.
type immediate struct{ *fakeHandler }

func (immediate) Ask(_ wire.Event, answer func(wire.Decision)) func() {
	answer(wire.NoDecision)
	return nil
}

func TestAskAtOnce(t *testing.T) {
	home := newHome(t)
	start(t, newServer(immediate{newFakeHandler()}), home)
	conn := dial(t, home)
	write(t, conn, ask(1))
	if r := readReply(t, conn); r.RequestID != ask(1).Request.ID || r.Decision != wire.NoDecision {
		t.Errorf("got %+v", r)
	}
}

func TestHookLeaves(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)

	conn := dial(t, home)
	write(t, conn, ask(1))
	a := receive(t, "the request", h.asks)
	conn.Close()
	receive(t, "gone", a.left)
	for range 3 {
		a.answer(wire.Allow)
	}

	// The same for a hook that breaks the rules by sending more.
	conn = dial(t, home)
	write(t, conn, ask(2))
	b := receive(t, "the second request", h.asks)
	write(t, conn, ask(2))
	receive(t, "the second gone", b.left)
	b.answer(wire.Allow)
	// Windows drops the reply when unread data is left, which is fine here.
	if got, _ := io.ReadAll(conn); strings.Contains(string(got), string(wire.Allow)) {
		t.Errorf("got %s after an extra line", got)
	}

	write(t, dial(t, home), event(3)) // still working
	receive(t, "an event", h.events)
	if a.gone.Load() != 1 || b.gone.Load() != 1 {
		t.Errorf("gone was called %d and %d times", a.gone.Load(), b.gone.Load())
	}
}

func TestAnswerRace(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	stop := start(t, newServer(h), home)

	const rounds = 100
	all := make([]asked, rounds)
	answered := make([]bool, rounds)
	for i := range rounds {
		conn := dial(t, home)
		write(t, conn, ask(i))
		all[i] = receive(t, "the request", h.asks)
		var both sync.WaitGroup
		both.Go(func() { all[i].answer(wire.Allow) })
		both.Go(func() { all[i].answer(wire.Deny) })
		if i%2 == 0 {
			conn.Close()
		} else {
			r := readReply(t, conn)
			answered[i] = r.Decision == wire.Allow || r.Decision == wire.Deny
		}
		both.Wait()
	}
	stop()
	for i, a := range all {
		if n := a.gone.Load(); n > 1 || answered[i] && n != 0 {
			t.Errorf("round %d: gone was called %d times, answered %v", i, n, answered[i])
		}
	}
}

func TestFiftyAtOnce(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)

	const hooks = 50
	want := func(n int) wire.Decision {
		return []wire.Decision{wire.Allow, wire.Deny, wire.NoDecision}[n%3]
	}
	got := make([]wire.Reply, hooks)
	errs := make([]error, hooks)
	var all sync.WaitGroup
	path, _ := SocketPath(home)
	for n := range hooks {
		all.Go(func() {
			errs[n] = func() error {
				conn, err := net.Dial("unix", path)
				if err != nil {
					return err
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(patience))
				line, err := wire.Encode(ask(n))
				if err != nil {
					return err
				}
				if _, err := conn.Write(line); err != nil {
					return err
				}
				return json.NewDecoder(conn).Decode(&got[n])
			}()
		})
	}
	// Nothing is answered until all of them are waiting at the same time.
	waiting := make([]asked, hooks)
	for i := range waiting {
		waiting[i] = receive(t, "all requests", h.asks)
	}
	for _, a := range waiting {
		n, err := strconv.Atoi(a.ev.Request.ID)
		if err != nil {
			t.Fatal(err)
		}
		go a.answer(want(n))
	}
	all.Wait()
	for n := range hooks {
		if errs[n] != nil {
			t.Errorf("hook %d: %v", n, errs[n])
		} else if got[n].RequestID != ask(n).Request.ID || got[n].Decision != want(n) {
			t.Errorf("hook %d got %+v, want %q", n, got[n], want(n))
		}
	}
	for _, a := range waiting {
		if a.gone.Load() != 0 {
			t.Errorf("gone was called for the answered request %s", a.ev.Request.ID)
		}
	}
}

func TestBadLines(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)

	good, err := wire.Encode(ask(1))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSuffix(string(good), "\n")
	long := ask(1)
	long.Request.Detail = strings.Repeat("x", wire.MaxLine)
	tooLong, err := json.Marshal(long)
	if err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]string{
		"not JSON":         "hello\n",
		"two values":       text + text + "\n",
		"more than a line": string(good) + "{}\n",
		"wrong version":    strings.Replace(text, `"v":1`, `"v":2`, 1) + "\n",
		"unknown kind":     strings.Replace(text, `"kind":"ask"`, `"kind":"allow"`, 1) + "\n",
		"unknown field":    strings.Replace(text, `"v":1`, `"v":1,"sudo":true`, 1) + "\n",
		"unknown inside":   strings.Replace(text, `"wait_ms"`, `"extra":1,"wait_ms"`, 1) + "\n",
		"unknown op":       `{"v":1,"op":"approve"}` + "\n",
		"op version":       `{"v":2,"op":"status"}` + "\n",
		"too long":         string(tooLong) + "\n",
	} {
		conn := dial(t, home)
		// The companion may close early on a long line, so the write can fail.
		conn.Write([]byte(line))
		wantClosed(t, conn)
		if len(h.asks) > 0 || len(h.events) > 0 {
			t.Fatalf("%s reached the handler", name)
		}
	}

	// An event is only a notice, so a newer hook may add a field to it.
	line, err := wire.Encode(event(2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t, home).Write([]byte(strings.Replace(string(line), `"v":1`, `"v":1,"new":1`, 1))); err != nil {
		t.Fatal(err)
	}
	receive(t, "the event", h.events)
}

func TestSlowLine(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	s := newServer(h)
	s.lineTime = 50 * time.Millisecond
	start(t, s, home)
	line, err := wire.Encode(ask(1))
	if err != nil {
		t.Fatal(err)
	}
	silent, partial := dial(t, home), dial(t, home)
	partial.Write(line[:len(line)-1]) // the newline never comes
	wantClosed(t, silent)
	wantClosed(t, partial)
	if len(h.asks) > 0 {
		t.Error("half a line reached the handler")
	}
}

func TestConnectionCap(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	s := newServer(h)
	s.slots = make(chan struct{}, 2)
	start(t, s, home)
	waitFor(t, "free places", func() bool { return len(s.slots) == 0 })

	first, second := dial(t, home), dial(t, home)
	write(t, first, ask(1))
	write(t, second, ask(2))
	a := receive(t, "the first request", h.asks)
	b := receive(t, "the second request", h.asks)

	wantClosed(t, dial(t, home))

	a.answer(wire.Deny)
	b.answer(wire.Deny)
	readReply(t, first)
	readReply(t, second)
	waitFor(t, "free places", func() bool { return len(s.slots) == 0 })
	write(t, dial(t, home), event(3))
	receive(t, "an event", h.events)
}

func TestStopReleases(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	s := newServer(h)
	s.lineTime = time.Hour // stopping must not wait for it
	stop := start(t, s, home)
	conn := dial(t, home)
	write(t, conn, ask(1))
	a := receive(t, "the request", h.asks)
	silent := dial(t, home) // has not sent its line yet
	stop()
	if r := readReply(t, conn); r.Decision != wire.NoDecision {
		t.Errorf("got %+v", r)
	}
	wantClosed(t, silent)
	if n := a.gone.Load(); n != 1 {
		t.Errorf("gone was called %d times", n)
	}
	a.answer(wire.Allow)

	path, _ := SocketPath(home)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}
	start(t, newServer(h), home) // the lock is free again
}

func refuseSecond(t *testing.T, home string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if err := Serve(ctx, home, newFakeHandler()); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("a second companion got %v", err)
	}
}

func TestOnlyOne(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	start(t, newServer(h), home)
	refuseSecond(t, home)
	write(t, dial(t, home), event(1))
	receive(t, "an event at the first companion", h.events)
}

func TestStaleSocket(t *testing.T) {
	home := newHome(t)
	path, _ := SocketPath(home)
	for _, dir := range []string{home, filepath.Dir(path)} {
		if err := EnsurePrivate(dir); err != nil {
			t.Fatal(err)
		}
	}
	old, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	old.(*net.UnixListener).SetUnlinkOnClose(false)
	old.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("no socket left behind: %v", err)
	}
	if _, err := Status(context.Background(), home); err != ErrNotRunning {
		t.Errorf("status with a stale socket: %v", err)
	}
	h := newFakeHandler()
	start(t, newServer(h), home)
	write(t, dial(t, home), event(1))
	receive(t, "an event", h.events)
}

func TestStatus(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	if _, err := Status(context.Background(), home); err != ErrNotRunning {
		t.Errorf("without a companion: %v", err)
	}
	h.status = map[string]int{"sessions": 2}
	start(t, newServer(h), home)
	got, err := Status(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"sessions":2}` {
		t.Errorf("got %s", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Status(ctx, home); err == nil || err == ErrNotRunning {
		t.Errorf("with an ended context: %v", err)
	}
}

func TestStatusTooBig(t *testing.T) {
	home, h := newHome(t), newFakeHandler()
	h.status = strings.Repeat("x", wire.MaxLine)
	start(t, newServer(h), home)
	if _, err := Status(context.Background(), home); err == nil || err == ErrNotRunning {
		t.Errorf("got %v", err)
	}
}

// A user name can hold letters outside ASCII, and it is part of the path.
func TestOtherLetters(t *testing.T) {
	home, h := newHome(t)+"-é-日本", newFakeHandler()
	start(t, newServer(h), home)
	write(t, dial(t, home), event(1))
	receive(t, "an event", h.events)
}

func TestLongHomeIsRefused(t *testing.T) {
	home := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
	for name, err := range map[string]error{
		"Serve":  Serve(context.Background(), home, newFakeHandler()),
		"Status": func() error { _, err := Status(context.Background(), home); return err }(),
	} {
		if err == nil || !strings.Contains(err.Error(), "path is too long") || !strings.Contains(err.Error(), HomeVariable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Lstat(home); err == nil {
		t.Error("the folder was created anyway")
	}
}

func TestStopCommand(t *testing.T) {
	home := newHome(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := newFakeHandler()
	h.status, h.stop = struct{}{}, cancel
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, home, h) }()
	waitFor(t, "the companion", func() bool { _, err := Status(t.Context(), home); return err == nil })
	if err := Stop(t.Context(), home); err != nil {
		t.Fatal(err)
	}
	if _, err := Status(t.Context(), home); !errors.Is(err, ErrNotRunning) {
		t.Errorf("after stopping: %v", err)
	}
	if err := receive(t, "the server to stop", done); err != nil {
		t.Error(err)
	}
	if err := Stop(t.Context(), home); !errors.Is(err, ErrNotRunning) {
		t.Errorf("stopping twice: %v", err)
	}
}
