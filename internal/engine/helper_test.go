package engine

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

var (
	start  = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	hub    = Peer{MayApprove: true}
	laptop = Peer{Name: "laptop", MayApprove: true}
	guest  = Peer{Name: "guest"}
)

const longWait = 600_000 // ms, as long as the hooks wait by default

// rig drives an engine with a clock of its own.
type rig struct {
	t *testing.T
	*Engine
	now time.Time
}

func defaults() Options {
	n := 0
	return Options{
		Controls: map[Control]Gesture{
			"a1": {Double: "focus_window", Hold: "forget_session"},
			"a2": {Double: "focus_window", Hold: "forget_session"},
			"a3": {Double: "focus_window", Hold: "forget_session"},
			"c1": {Tap: "key:Shift+Up", Hold: "key:Shift+Down"},
			"c2": {Tap: "approve"},
			"c3": {Tap: "decline", Hold: "to_screen"},
			"c4": {Tap: "new_session"},
			"c5": {WhileHeld: "key:F13"},
			"c6": {Tap: "key:Enter"},
			"kl": {Tap: "key:PageUp", TapWaiting: "key:Up"},
			"kr": {Tap: "key:PageDown", TapWaiting: "key:Down"},
			"jp": {Tap: "none"},
		},
		HoldAfter:          600 * time.Millisecond,
		DoubleWithin:       350 * time.Millisecond,
		HoldCodex:          30 * time.Second,
		HoldClaude:         9 * time.Minute,
		HoldClaudeSubagent: 30 * time.Second,
		ForgetAfter:        3 * time.Hour,
		NewTag: func() string {
			n++
			return fmt.Sprintf("tag%d", n)
		},
	}
}

// newRig returns an engine with a real pad connected.
func newRig(t *testing.T, change ...func(*Options)) *rig {
	t.Helper()
	o := defaults()
	for _, f := range change {
		f(&o)
	}
	e, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, Engine: e, now: start}
	r.Pad(r.now, PadStatus{Connected: true})
	return r
}

func (r *rig) wait(d time.Duration) { r.now = r.now.Add(d) }

// run lets time pass the way the hub does, with a tick every 50 ms.
func (r *rig) run(d time.Duration) []Effect {
	var out []Effect
	for end := r.now.Add(d); r.now.Before(end); {
		r.wait(min(50*time.Millisecond, end.Sub(r.now)))
		out = append(out, r.Tick(r.now)...)
	}
	return out
}

// hold keeps a control down for long enough and then releases it.
func (r *rig) hold(c Control) []Effect {
	out := append(r.down(c), r.run(600*time.Millisecond)...)
	return append(out, r.up(c)...)
}

// event builds an event of Claude Code session n on the hub.
func event(n int, kind wire.Kind) wire.Event {
	ev := wire.Event{
		V: wire.Version, Tool: wire.Claude, Session: sessionID(n), Kind: kind,
		Cwd: fmt.Sprintf(`C:\Users\you\code\app-%d`, n), PID: 1000 + n,
	}
	if kind == wire.KindAsk {
		ev.Request = &wire.Request{
			ID: requestID(n), ToolName: "Bash", Summary: "go test", Detail: "go test ./...",
			Answerable: true, WaitMS: longWait,
		}
		ev.Fingerprint = fmt.Sprintf("fp%d", n)
	}
	return ev
}

func sessionID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func requestID(n int) string { return fmt.Sprintf("00000000-request-%d", n) }
func ref(n int) RequestRef   { return RequestRef{ID: requestID(n)} }

func (r *rig) send(n int, kinds ...wire.Kind) []Effect {
	var out []Effect
	for _, kind := range kinds {
		out = append(out, r.Event(r.now, hub, event(n, kind))...)
	}
	return out
}

// ask sends a request with its own id for session n.
func (r *rig) ask(session, request int) []Effect {
	ev := event(session, wire.KindAsk)
	ev.Request.ID = requestID(request)
	ev.Fingerprint = fmt.Sprintf("fp%d", request)
	return r.Event(r.now, hub, ev)
}

func (r *rig) down(c Control) []Effect {
	return r.Input(r.now, Input{Control: c, Kind: Down, Tag: r.tag()})
}

func (r *rig) up(c Control) []Effect {
	return r.Input(r.now, Input{Control: c, Kind: Up, Tag: r.tag()})
}

// tap presses and releases a control within 50 ms.
func (r *rig) tap(c Control) []Effect {
	out := r.down(c)
	r.wait(50 * time.Millisecond)
	return append(out, r.up(c)...)
}

func (r *rig) tag() string {
	if s := r.View(r.now).Showing; s != nil {
		return s.Tag
	}
	return ""
}

func (r *rig) states() string {
	v := r.View(r.now)
	b := make([]byte, Keys)
	for i, k := range v.Keys {
		b[i] = byte(k.State)
	}
	return string(b)
}

func (r *rig) wantStates(want string) {
	r.t.Helper()
	if got := r.states(); got != want {
		r.t.Errorf("keys show %q, want %q", got, want)
	}
}

func (r *rig) want(got []Effect, want ...Effect) {
	r.t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		r.t.Errorf("effects\n got %+v\nwant %+v", got, want)
	}
}

// keyOf returns the key of session n on the hub, or 0.
func (r *rig) keyOf(n int) int {
	saved := r.Save()
	i := slices.IndexFunc(saved, func(s Saved) bool { return s.Ref.ID == sessionID(n) })
	if i < 0 {
		return 0
	}
	return saved[i].Key
}

func allowed(n int) Answer    { return Answer{Request: ref(n), Decision: wire.Allow} }
func denied(n int) Answer     { return Answer{Request: ref(n), Decision: wire.Deny} }
func noDecision(n int) Answer { return Answer{Request: ref(n), Decision: wire.NoDecision} }
