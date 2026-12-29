package engine

import (
	"math"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// showing returns a rig where session 1 is selected and its request 1 has been
// on show for long enough.
func showing(t *testing.T, change ...func(*Options)) *rig {
	t.Helper()
	r := newRig(t, change...)
	r.ask(1, 1)
	r.want(r.tap("a1"))
	r.Shown(r.now, r.tag())
	r.wait(MinShown)
	return r
}

func requireView(o *Options) { o.RequireView = true }

func TestWhoIsHeld(t *testing.T) {
	const second = 1000
	for _, tt := range []struct {
		name   string
		from   Peer
		pad    PadStatus
		change func(*Options)
		edit   func(*wire.Event)
		held   bool
	}{
		{name: "from this computer", from: hub, pad: PadStatus{Connected: true}, held: true},
		{name: "from a computer that may approve", from: laptop, pad: PadStatus{Connected: true}, held: true},
		{name: "from a computer that may not", from: guest, pad: PadStatus{Connected: true}},
		{name: "no pad", from: hub},
		{name: "simulated pad", from: hub, pad: PadStatus{Connected: true, Simulated: true}},
		{name: "simulated pad in the simulator", from: hub, pad: PadStatus{Connected: true, Simulated: true},
			change: func(o *Options) { o.SandboxOnly = true }, held: true},
		{name: "nothing shows the request", from: hub, pad: PadStatus{Connected: true, NoView: true}, change: requireView},
		{name: "nothing shows it and that is fine", from: hub, pad: PadStatus{Connected: true, NoView: true}, held: true},
		{name: "shown somewhere", from: hub, pad: PadStatus{Connected: true}, change: requireView, held: true},
		{name: "needs more than a yes", from: hub, pad: PadStatus{Connected: true},
			edit: func(ev *wire.Event) { ev.Request.Answerable = false }},
		{name: "hook can't wait", from: hub, pad: PadStatus{Connected: true},
			edit: func(ev *wire.Event) { ev.Request.WaitMS = 2 * second }},
		{name: "hook waits a little longer", from: hub, pad: PadStatus{Connected: true},
			edit: func(ev *wire.Event) { ev.Request.WaitMS = 2*second + 1 }, held: true},
		{name: "waiting time missing", from: hub, pad: PadStatus{Connected: true},
			edit: func(ev *wire.Event) { ev.Request.WaitMS = 0 }},
		{name: "waiting time nonsense", from: hub, pad: PadStatus{Connected: true},
			edit: func(ev *wire.Event) { ev.Request.WaitMS = math.MinInt64 }},
		{name: "holding turned off", from: hub, pad: PadStatus{Connected: true},
			change: func(o *Options) { o.HoldClaude = 0 }},
		{name: "no usable tag", from: hub, pad: PadStatus{Connected: true},
			change: func(o *Options) { o.NewTag = func() string { return "" } }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			change := tt.change
			if change == nil {
				change = func(*Options) {}
			}
			r := newRig(t, change)
			r.Pad(r.now, tt.pad)
			ev := event(1, wire.KindAsk)
			if tt.edit != nil {
				tt.edit(&ev)
			}
			got := r.Event(r.now, tt.from, ev)
			if tt.held {
				r.want(got)
				r.wantStates("a-----")
				return
			}
			r.want(got, Answer{Request: RequestRef{tt.from.Name, requestID(1)}})
			r.wantStates("s-----")
			if len(r.usedTags) != 0 {
				t.Error("the request was held for a moment")
			}
		})
	}
}

func TestBadMessages(t *testing.T) {
	r := newRig(t)
	ev := event(1, wire.KindAsk)
	ev.V = wire.Version + 1
	r.want(r.Event(r.now, hub, ev), noDecision(1))
	ev = event(1, "something_new")
	r.want(r.Event(r.now, hub, ev))
	r.wantStates("------")
}

func TestHoldTime(t *testing.T) {
	for _, tt := range []struct {
		name  string
		tool  wire.Tool
		agent string
		wait  int64 // ms
		want  time.Duration
	}{
		{"Codex", wire.Codex, "", longWait, 30 * time.Second},
		{"Codex subagent", wire.Codex, "sub1", longWait, 30 * time.Second},
		{"Claude Code subagent", wire.Claude, "sub1", longWait, 30 * time.Second},
		{"Claude Code", wire.Claude, "", longWait, 9 * time.Minute},
		{"the hook gives up earlier", wire.Claude, "", 60_000, 58 * time.Second},
		{"the hook waits forever", wire.Claude, "", math.MaxInt64, 9 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			ev := event(1, wire.KindAsk)
			ev.Tool, ev.Agent, ev.Request.WaitMS = tt.tool, tt.agent, tt.wait
			r.Event(r.now, hub, ev)
			r.tap("a1")
			r.now = start
			if got := r.View(r.now).Showing.Deadline.Sub(start); got != tt.want {
				t.Fatalf("held for %v, want %v", got, tt.want)
			}
			r.wait(tt.want - time.Millisecond)
			r.want(r.Tick(r.now))
			r.wait(time.Millisecond)
			r.want(r.Tick(r.now), noDecision(1))
			r.wantStates("s-----")
			r.want(r.Tick(r.now))
		})
	}
}

func TestApprove(t *testing.T) {
	for _, tt := range []struct {
		name  string
		press func(*rig) Input // changes something and returns the press
		want  bool
	}{
		{"everything in order", func(r *rig) Input { return Input{Tag: "tag1"} }, true},
		{"just in time", func(r *rig) Input { r.wait(MaxPressAge); return Input{Tag: "tag1", Age: MaxPressAge} }, true},
		{"too old", func(r *rig) Input {
			r.wait(time.Second)
			return Input{Tag: "tag1", Age: MaxPressAge + time.Millisecond}
		}, false},
		{"from the future", func(r *rig) Input { return Input{Tag: "tag1", Age: -time.Millisecond} }, false},
		{"no tag", func(r *rig) Input { return Input{} }, false},
		{"another tag", func(r *rig) Input { return Input{Tag: "tag9"} }, false},
		{"pressed before it was on show long enough", func(r *rig) Input {
			return Input{Tag: "tag1", Age: time.Millisecond}
		}, false},
		{"after it was hidden", func(r *rig) Input { r.Hidden(r.now); return Input{Tag: "tag1"} }, false},
		{"hidden and shown again just now", func(r *rig) Input {
			r.Hidden(r.now)
			r.Shown(r.now, "tag1")
			r.wait(MinShown - time.Millisecond)
			return Input{Tag: "tag1"}
		}, false},
		{"hidden and shown again for long enough", func(r *rig) Input {
			r.Hidden(r.now)
			r.Shown(r.now, "tag1")
			r.wait(MinShown)
			return Input{Tag: "tag1"}
		}, true},
		{"another session selected", func(r *rig) Input {
			r.ask(2, 2)
			r.tap("a2")
			r.Shown(r.now, "tag2")
			r.wait(time.Second)
			return Input{Tag: "tag1"}
		}, false},
		{"away and back again", func(r *rig) Input {
			r.send(2, wire.KindWorking)
			r.tap("a2")
			r.tap("a1")
			return Input{Tag: "tag1"}
		}, false},
		{"after the deadline, before the next tick", func(r *rig) Input {
			r.wait(9 * time.Minute)
			return Input{Tag: "tag1"}
		}, false},
		{"a newer request of the same session", func(r *rig) Input {
			r.ask(1, 2)
			return Input{Tag: "tag2"}
		}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := showing(t, requireView)
			in := tt.press(r)
			in.Control, in.Kind = "c2", Down
			got := r.Input(r.now, in)
			if !tt.want {
				r.want(got, Nope{})
				return
			}
			r.want(got, allowed(1))
			r.wantStates("w-----")
			r.want(r.Input(r.now, in), Nope{})
			r.want(r.Close(r.now))
		})
	}
}

func TestShownHasToNameTheRequest(t *testing.T) {
	r := newRig(t, requireView)
	r.ask(1, 1)
	r.Shown(r.now, "tag1") // not selected yet
	r.tap("a1")
	r.wait(time.Minute)
	r.want(r.tap("c2"), Nope{})
	r.Shown(r.now, "tag9")
	r.wait(time.Second)
	r.want(r.tap("c2"), Nope{})
	r.Shown(r.now, "tag1")
	r.wait(MinShown / 2)
	r.Shown(r.now, "tag1") // still shown, so the time goes on
	r.wait(MinShown / 2)
	r.want(r.down("c2"), allowed(1))
}

func TestWithoutRequireView(t *testing.T) {
	r := newRig(t)
	r.ask(1, 1)
	r.down("a1")
	r.up("a1")
	r.wait(MinShown - time.Millisecond)
	r.want(r.down("c2"), Nope{})
	r.wait(time.Millisecond)
	r.want(r.down("c2"), allowed(1))
}

func TestParallelRequests(t *testing.T) {
	r := showing(t)
	r.ask(1, 2)
	r.ask(1, 3)
	if s := r.View(r.now).Showing; s.Tag != "tag1" || s.Queued != 2 || s.Request.ID != requestID(1) {
		t.Fatalf("showing %+v", s)
	}
	r.want(r.down("c2"), allowed(1))
	r.want(r.down("c2"), Nope{}) // the next one needs its own time and press
	r.wantStates("a-----")
	r.wait(MinShown)
	r.want(r.tap("c3"), denied(2))
	r.wait(MinShown)
	r.want(r.down("c2"), allowed(3))
	r.wantStates("w-----")
}

func TestAnswerLeavesOtherWaitsAlone(t *testing.T) {
	r := showing(t)
	other := event(1, wire.KindAsk)
	other.Request.ID = requestID(2)
	other.Request.Answerable = false
	r.want(r.Event(r.now, hub, other), noDecision(2))
	r.wantStates("a-----")
	r.want(r.down("c2"), allowed(1))
	r.wantStates("s-----")
}

func TestDuplicateRequest(t *testing.T) {
	r := showing(t)
	r.want(r.ask(2, 1), noDecision(1))
	r.want(r.down("c2"), Nope{})
	r.wantStates("s-----")

	r = showing(t)
	r.want(r.Event(r.now, laptop, event(1, wire.KindAsk)))
	r.want(r.down("c2"), allowed(1)) // the same id on another computer is another request
	r.want(r.Close(r.now), Answer{Request: RequestRef{"laptop", requestID(1)}})
}

func TestReleases(t *testing.T) {
	for _, tt := range []struct {
		name    string
		release func(*rig) []Effect
		want    []Effect
		state   string
	}{
		{"pad gone", func(r *rig) []Effect { return r.Pad(r.now, PadStatus{}) }, []Effect{noDecision(1)}, "s-----"},
		{"pad replaced by a simulated one", func(r *rig) []Effect {
			return r.Pad(r.now, PadStatus{Connected: true, Simulated: true})
		}, []Effect{noDecision(1)}, "s-----"},
		{"nothing can show requests any more", func(r *rig) []Effect {
			r.opts.RequireView = true
			return r.Pad(r.now, PadStatus{Connected: true, NoView: true})
		}, []Effect{noDecision(1)}, "s-----"},
		{"pad connected again at once", func(r *rig) []Effect {
			return r.Pad(r.now, PadStatus{Connected: true})
		}, nil, "a-----"},
		{"connection closed", func(r *rig) []Effect { return r.Gone(r.now, ref(1)) }, nil, "s-----"},
		{"another connection closed", func(r *rig) []Effect {
			return r.Gone(r.now, RequestRef{"laptop", requestID(1)})
		}, nil, "a-----"},
		{"link of another computer lost", func(r *rig) []Effect { return r.PeerLost(r.now, "laptop") }, nil, "a-----"},
		{"closing", func(r *rig) []Effect { return r.Close(r.now) }, []Effect{noDecision(1)}, "s-----"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := showing(t)
			r.want(tt.release(r), tt.want...)
			r.wantStates(tt.state)
			if tt.state == "a-----" {
				return
			}
			r.want(r.Gone(r.now, ref(1)))
			for _, effect := range r.tap("c2") {
				if _, answer := effect.(Answer); answer {
					t.Errorf("answered after the release: %+v", effect)
				}
			}
			r.want(r.Close(r.now))
		})
	}
}

func TestGoneEndsWithTheNextSignOfLife(t *testing.T) {
	r := showing(t)
	r.Gone(r.now, ref(1))
	r.send(1, wire.KindWorking)
	r.wantStates("w-----")
}

func TestPeerLost(t *testing.T) {
	r := newRig(t)
	r.ask(1, 1)
	r.Event(r.now, laptop, event(1, wire.KindAsk))
	r.want(r.PeerLost(r.now, "laptop"), Answer{Request: RequestRef{"laptop", requestID(1)}})
	r.wantStates("as----")
	r.want(r.PeerLost(r.now, "laptop"))
}

func TestNothingIsHeldAfterClose(t *testing.T) {
	r := newRig(t)
	r.want(r.Close(r.now))
	r.want(r.ask(1, 1), noDecision(1))
	r.want(r.Tick(r.now))
	r.want(r.tap("c6"))
}

func TestTagsAreNeverReused(t *testing.T) {
	tags := []string{"x", "x", "", "y", "x"}
	r := newRig(t, func(o *Options) {
		o.NewTag = func() string {
			if len(tags) == 0 {
				return "x"
			}
			tag := tags[0]
			tags = tags[1:]
			return tag
		}
	})
	r.ask(1, 1)
	r.tap("a1")
	first := r.tag()
	r.send(1, wire.KindDone)
	r.want(r.ask(1, 2))
	if first != "x" || r.tag() != "y" {
		t.Errorf("tags %q and %q, want x and y", first, r.tag())
	}
	r.want(r.ask(1, 3), noDecision(3)) // only used tags are left
}

func TestRandomTag(t *testing.T) {
	a, b := randomTag(), randomTag()
	if len(a) != 6 || a == b {
		t.Errorf("tags %q and %q", a, b)
	}
}

func TestPadScreenGoesBlank(t *testing.T) {
	r := newRig(t, requireView)
	screen := PadStatus{Connected: true, HasScreen: true}
	r.Pad(r.now, screen)
	r.ask(1, 1)
	r.tap("a1")
	r.Shown(r.now, "tag1")
	r.wait(MinShown)
	r.Pad(r.now, screen)
	r.want(r.down("c2"), Nope{})
	r.Shown(r.now, "tag1")
	r.wait(MinShown)
	r.want(r.down("c2"), allowed(1))
}

func TestWaitingCount(t *testing.T) {
	r := newRig(t)
	r.ask(1, 1)
	r.send(2, wire.KindScreenWait)
	r.send(3, wire.KindWorking)
	if got := r.View(r.now).Waiting; got != 2 {
		t.Errorf("%d waiting, want 2", got)
	}
	r.tap("a1")
	if got := r.View(r.now).Waiting; got != 1 {
		t.Errorf("%d others waiting, want 1", got)
	}
}
