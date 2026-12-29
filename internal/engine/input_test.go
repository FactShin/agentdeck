package engine

import (
	"slices"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

func TestSelecting(t *testing.T) {
	r := newRig(t)
	if v := r.View(r.now); v.Selected != 0 || v.Showing != nil {
		t.Fatalf("something is selected at the start: %+v", v)
	}
	r.send(1, wire.KindDone)
	r.send(2, wire.KindError)
	r.want(r.tap("a3"), Nope{Key: 3})

	r.want(r.down("a1"))
	r.wantStates("de----") // the tap counts on release, because a hold is possible
	r.want(r.up("a1"))
	r.wantStates("ie----")
	r.want(r.tap("a2"))
	r.wantStates("ii----")
	if v := r.View(r.now); v.Selected != 2 || v.Showing.Session.Folder != "app-2" {
		t.Errorf("selected %d, showing %+v", v.Selected, v.Showing)
	}
	r.send(2, wire.KindEnd)
	if got := r.View(r.now).Selected; got != 0 {
		t.Errorf("selected %d after the session ended", got)
	}
}

func TestSelectingWithoutAHoldAction(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindWorking)
	for n := 2; n <= 4; n++ {
		r.send(n, wire.KindWorking)
	}
	r.want(r.down("a4")) // not in the settings, a tap still selects
	if got := r.View(r.now).Selected; got != 4 {
		t.Errorf("selected %d, want 4", got)
	}
}

func TestAgentKeyThatChangedHands(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindWorking)
	r.down("a1")
	r.send(1, wire.KindEnd)
	r.send(2, wire.KindStart)
	r.wantKeys(map[int]int{2: 1})
	r.want(r.up("a1"), Nope{Key: 1})

	r.down("a1")
	r.send(2, wire.KindEnd)
	r.send(3, wire.KindStart)
	r.want(r.run(600*time.Millisecond), Nope{Key: 1})
	r.wantStates("i-----")
}

func TestDoublePress(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindWorking)
	r.send(2, wire.KindWorking)
	focus := Focus{Session: SessionInfo{
		Ref:    SessionRef{Tool: wire.Claude, ID: sessionID(1)},
		Folder: "app-1", Cwd: `C:\Users\you\code\app-1`, PID: 1001,
	}}

	r.want(r.tap("a1"))
	r.wait(300 * time.Millisecond)
	r.want(r.tap("a1"), focus)
	r.want(r.tap("a1")) // a third press starts again
	r.want(r.tap("a1"), focus)

	r.want(r.tap("a1"))
	r.wait(301 * time.Millisecond) // 351 ms from press to press
	r.want(r.tap("a1"))
	r.want(r.tap("a2"))
	r.want(r.tap("a1"))
	r.Pad(r.now, PadStatus{Connected: true})
	r.want(r.tap("a1"))
}

func TestHoldAndTap(t *testing.T) {
	for _, tt := range []struct {
		name string
		play func(*rig) []Effect
		want []Effect
	}{
		{"tap", func(r *rig) []Effect { return r.tap("c1") }, []Effect{SendKeys{Chord: "Shift+Up"}}},
		{"hold", func(r *rig) []Effect {
			out := r.down("c1")
			r.wait(599 * time.Millisecond)
			out = append(out, r.Tick(r.now)...)
			r.wait(time.Millisecond)
			out = append(out, r.Tick(r.now)...)
			out = append(out, r.Tick(r.now)...)
			return append(out, r.up("c1")...)
		}, []Effect{SendKeys{Chord: "Shift+Down"}}},
		{"released between two ticks", func(r *rig) []Effect {
			out := append(r.down("c1"), r.run(590*time.Millisecond)...)
			r.wait(20 * time.Millisecond)
			return append(out, r.up("c1")...)
		}, []Effect{SendKeys{Chord: "Shift+Down"}}},
		{"released late but reported in time", func(r *rig) []Effect {
			out := r.down("c1")
			r.wait(610 * time.Millisecond)
			return append(out, r.Input(r.now, Input{Control: "c1", Kind: Up, Age: 100 * time.Millisecond})...)
		}, []Effect{SendKeys{Chord: "Shift+Up"}}},
		{"stale press", func(r *rig) []Effect {
			out := r.Input(r.now, Input{Control: "c1", Kind: Down, Age: 501 * time.Millisecond})
			return append(out, r.up("c1")...)
		}, []Effect{Nope{}}},
		{"stale press after a release got lost", func(r *rig) []Effect {
			r.down("c1")
			out := r.Input(r.now, Input{Control: "c1", Kind: Down, Age: 501 * time.Millisecond})
			return append(out, r.up("c1")...)
		}, []Effect{Nope{}}},
		{"stale release", func(r *rig) []Effect {
			r.down("c1")
			return r.Input(r.now, Input{Control: "c1", Kind: Up, Age: 501 * time.Millisecond})
		}, []Effect{Nope{}}},
		{"release without a press", func(r *rig) []Effect { return r.up("c1") }, nil},
		{"pad connected again in between", func(r *rig) []Effect {
			r.down("c1")
			r.Pad(r.now, PadStatus{Connected: true})
			return r.up("c1")
		}, nil},
		{"push to talk", func(r *rig) []Effect { return r.tap("c5") },
			[]Effect{SendKeys{Chord: "F13", Hold: true, Control: "c5"}}},
		{"no action", func(r *rig) []Effect { return r.tap("jp") }, nil},
		{"unknown control", func(r *rig) []Effect { return r.tap("c9") }, nil},
		{"unknown kind", func(r *rig) []Effect { return r.Input(r.now, Input{Control: "c1", Kind: "bump"}) }, nil},
		{"knob pressed like a key", func(r *rig) []Effect { return r.tap("kl") }, nil},
		{"key turned like a knob", func(r *rig) []Effect {
			return r.Input(r.now, Input{Control: "c6", Kind: Turn, Steps: 1})
		}, nil},
		{"no pad", func(r *rig) []Effect { r.Pad(r.now, PadStatus{}); return r.tap("c1") }, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			r.want(tt.play(r), tt.want...)
		})
	}
}

func TestKnob(t *testing.T) {
	turn := func(r *rig, steps int) []Effect {
		return r.Input(r.now, Input{Control: "kl", Kind: Turn, Steps: steps})
	}
	r := newRig(t)
	pageUp, up := SendKeys{Chord: "PageUp"}, SendKeys{Chord: "Up"}
	r.want(turn(r, 2), pageUp, pageUp)
	r.want(turn(r, 0))
	if got := len(turn(r, 1_000_000)); got != maxSteps {
		t.Errorf("%d keys for one message, want %d", got, maxSteps)
	}

	r.send(1, wire.KindScreenWait)
	r.want(turn(r, 1), pageUp) // it is not selected
	r.tap("a1")
	r.want(turn(r, 1), up)
	r.send(1, wire.KindWorking)
	r.want(turn(r, 1), pageUp)
	r.ask(1, 1)
	r.want(turn(r, 1), pageUp) // the pad can answer this one
}

// The press decides, not the release: tag, age and what was on show then.
func TestTapThatBeganEarlier(t *testing.T) {
	decline := func(r *rig, between func(*rig)) []Effect {
		r.want(r.down("c3"))
		between(r)
		return r.up("c3")
	}
	for _, tt := range []struct {
		name    string
		between func(*rig)
		want    []Effect
	}{
		{"nothing changed", func(r *rig) { r.wait(500 * time.Millisecond) }, []Effect{denied(1)}},
		{"a queued request arrived", func(r *rig) { r.ask(1, 2) }, []Effect{denied(1)}},
		{"another request is on show now", func(r *rig) {
			r.ask(1, 2)
			r.Gone(r.now, ref(1))
			r.wait(MinShown)
		}, []Effect{Nope{}}},
		{"another session was selected and this one again", func(r *rig) {
			r.send(2, wire.KindWorking)
			r.tap("a2")
			r.tap("a1")
			r.wait(400 * time.Millisecond)
		}, []Effect{Nope{}}},
		{"the pad was connected again", func(r *rig) { r.Pad(r.now, PadStatus{Connected: true}) }, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := showing(t)
			r.want(decline(r, tt.between), tt.want...)
		})
	}

	t.Run("pressed too early, released in time", func(t *testing.T) {
		r := newRig(t)
		r.ask(1, 1)
		r.tap("a1")
		r.wait(MinShown - 100*time.Millisecond)
		r.want(decline(r, func(r *rig) { r.wait(300 * time.Millisecond) }), Nope{})
	})
	t.Run("released with another tag", func(t *testing.T) {
		r := showing(t)
		r.want(r.down("c3"))
		r.want(r.Input(r.now, Input{Control: "c3", Kind: Up, Tag: "tag9"}), denied(1))
	})
	t.Run("pressed with another tag", func(t *testing.T) {
		r := showing(t)
		r.want(r.Input(r.now, Input{Control: "c3", Kind: Down, Tag: "tag9"}))
		r.want(r.up("c3"), Nope{})
	})
}

func TestHandToScreen(t *testing.T) {
	r := showing(t)
	r.ask(1, 2)
	r.want(r.hold("c3"), noDecision(1))
	r.wantStates("a-----")

	r.wait(50 * time.Millisecond)
	r.want(r.hold("c3"), noDecision(2))
	r.wantStates("s-----")
	r.want(r.hold("c3"), Nope{})

	r = showing(t)
	r.send(2, wire.KindWorking)
	r.down("c3")
	r.tap("a2")
	r.tap("a1")
	r.want(r.run(600*time.Millisecond), Nope{}) // another session was selected in between
}

func TestApproveByHolding(t *testing.T) {
	byHolding := func(o *Options) {
		o.Controls["c2"] = Gesture{Hold: "approve"}
		o.Controls["a1"] = Gesture{Hold: "approve"}
	}
	r := showing(t, byHolding)
	r.want(r.tap("c2"))
	r.want(r.hold("c2"), allowed(1))

	r = showing(t, byHolding)
	r.want(r.hold("a1"), allowed(1))

	r = showing(t, byHolding)
	r.ask(2, 2)
	r.tap("a2")
	r.wait(time.Second)
	r.want(r.hold("a1"), Nope{Key: 1}) // its own session is not the selected one
}

func TestTwoHoldsInOneTick(t *testing.T) {
	r := showing(t, func(o *Options) {
		o.Controls["c2"] = Gesture{Hold: "approve"}
		o.Controls["c4"] = Gesture{Hold: "approve"}
	})
	r.ask(1, 2)
	r.down("c2")
	r.Input(r.now, Input{Control: "c4", Kind: Down, Tag: "tag2"}) // the pad can't know this tag yet
	r.want(r.run(600*time.Millisecond), allowed(1), Nope{})
	r.wantStates("a-----")
}

func TestForgetSession(t *testing.T) {
	r := showing(t)
	r.want(r.hold("a1"), noDecision(1))
	r.wantStates("------")
	if got := r.View(r.now).Selected; got != 0 {
		t.Errorf("selected %d", got)
	}
}

func TestNewSessionAndFocus(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Controls["jp"] = Gesture{Tap: "focus_window"} })
	r.want(r.tap("c4"), Nope{})
	r.want(r.tap("jp"), Nope{})

	r.send(1, wire.KindWorking)
	r.tap("a1")
	info := r.View(r.now).Showing.Session
	r.want(r.tap("c4"), NewSession{Session: info})
	r.want(r.tap("jp"), Focus{Session: info})

	r.Event(r.now, laptop, event(2, wire.KindWorking))
	r.tap("a2")
	r.want(r.tap("c4"), Nope{}) // its process and folder are on another computer
	r.want(r.tap("jp"), Nope{})

	r.Restore(r.now, []Saved{{Ref: SessionRef{Tool: wire.Claude, ID: sessionID(3)}, Folder: "app-3", Key: 3}})
	r.tap("a3")
	r.want(r.tap("c4"), Nope{}) // the folder is not known yet
}

func TestGuardedKeys(t *testing.T) {
	guarded := []string{
		"Enter", "Shift+Enter", "Shift+Tab", "Tab", "Space", "shift + space", "Y", "y", "Shift+A", "1",
		"Ctrl+Enter", "Alt+Enter", "Ctrl+M", "ctrl+j", "Ctrl+Alt+M", // Enter to many terminals
	}
	free := []string{
		"F13", "Shift+F1", "Up", "Shift+Up", "Escape", "Ctrl+C", "Ctrl+Shift+V", "Alt+1", "Win+H", "PageDown", "Minus",
		"Win+M", "Alt+J",
	}

	press := func(t *testing.T, chord string, guard bool, prepare func(*rig)) []Effect {
		r := newRig(t, func(o *Options) {
			o.GuardKeys = guard
			o.Controls["c6"] = Gesture{Tap: "key:" + chord}
		})
		prepare(r)
		return r.tap("c6")
	}
	quiet := func(r *rig) { r.send(1, wire.KindWorking) }
	asking := func(r *rig) { r.ask(1, 1) }
	screen := func(r *rig) { r.send(1, wire.KindScreenWait) }
	remote := func(r *rig) { r.Event(r.now, laptop, event(1, wire.KindAsk)) }
	noKey := func(r *rig) {
		for n := 1; n <= 7; n++ {
			r.send(n, wire.KindWorking)
		}
		r.send(8, wire.KindScreenWait)
	}

	for _, chord := range guarded {
		sent := SendKeys{Chord: chord}
		r := &rig{t: t}
		r.want(press(t, chord, true, quiet), sent)
		r.want(press(t, chord, true, asking), Nope{})
		r.want(press(t, chord, true, screen), Nope{})
		r.want(press(t, chord, true, noKey), Nope{})
		r.want(press(t, chord, true, remote), sent)
		r.want(press(t, chord, false, asking), sent)
	}
	for _, chord := range free {
		(&rig{t: t}).want(press(t, chord, true, asking), SendKeys{Chord: chord})
	}
}

func TestGuardCoversEveryGesture(t *testing.T) {
	r := newRig(t, func(o *Options) {
		o.GuardKeys = true
		o.Controls["c1"] = Gesture{Tap: "key:Up", Hold: "key:Enter"}
		o.Controls["c5"] = Gesture{WhileHeld: "key:Space"}
		o.Controls["kl"] = Gesture{Tap: "key:Up", TapWaiting: "key:Tab"}
	})
	r.send(1, wire.KindScreenWait)
	r.tap("a1")
	r.want(r.down("c5"), Nope{})
	r.want(r.Input(r.now, Input{Control: "kl", Kind: Turn, Steps: 3}), Nope{})
	r.want(r.hold("c1"), Nope{})
}

func TestGuardWithWindowInFront(t *testing.T) {
	var asked SessionInfo
	var others []SessionInfo
	calls, inFront := 0, true
	r := newRig(t, func(o *Options) {
		o.GuardKeys = true
		o.InFront = func(s SessionInfo, rest []SessionInfo) bool {
			calls++
			asked, others = s, rest
			return inFront
		}
	})
	enter := SendKeys{Chord: "Enter"}
	r.ask(1, 1)
	r.want(r.tap("c6"), Nope{}) // waiting, but not selected
	r.send(2, wire.KindWorking)
	r.tap("a2")
	r.want(r.tap("c6"), Nope{}) // selected, but another one waits
	if calls != 0 {
		t.Error("the window was checked although the selected session does not wait")
	}

	r.tap("a1")
	r.want(r.tap("c6"), enter)
	if asked.PID != 1001 || len(others) != 0 {
		t.Errorf("asked about %+v and %+v", asked, others)
	}
	r.send(3, wire.KindScreenWait)
	r.Event(r.now, laptop, event(4, wire.KindScreenWait))
	r.want(r.tap("c6"), enter)
	if !slices.ContainsFunc(others, func(s SessionInfo) bool { return s.PID == 1003 }) || len(others) != 1 {
		t.Errorf("others %+v, want only the waiting one on this computer", others)
	}
	inFront = false
	r.want(r.tap("c6"), Nope{})
}
