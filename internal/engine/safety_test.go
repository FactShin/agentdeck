package engine

import (
	"math"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// These tests try to get a wrong answer out of the engine: for a request that
// was not on show, for another session or computer, twice, or never.

// answers collects what every hook connection was told.
type answers map[RequestRef][]wire.Decision

func (a answers) add(out []Effect) {
	for _, effect := range out {
		if answer, ok := effect.(Answer); ok {
			a[answer.Request] = append(a[answer.Request], answer.Decision)
		}
	}
}

// wantUndecided checks that nothing was allowed or declined, and that no
// connection was answered twice.
func (a answers) wantUndecided(t *testing.T) {
	t.Helper()
	for request, got := range a {
		if len(got) != 1 || got[0] != wire.NoDecision {
			t.Errorf("request %v was answered with %q", request, got)
		}
	}
}

// Every change between pressing Approve and the moment it counts has to stop
// it, whether Approve is a hold or a tap.
func TestApproveWhileThingsChange(t *testing.T) {
	const working = wire.KindWorking
	const unchanged = "nothing changes"
	for _, tt := range []struct {
		name   string
		change func(*rig) []Effect
	}{
		{unchanged, func(*rig) []Effect { return nil }},
		{"another session is selected", func(r *rig) []Effect {
			out := append(r.ask(2, 2), r.tap("a2")...)
			r.Shown(r.now, r.tag())
			return out
		}},
		{"another session is selected and this one again", func(r *rig) []Effect {
			out := append(r.send(2, working), r.tap("a2")...)
			out = append(out, r.tap("a1")...)
			r.Shown(r.now, r.tag())
			return out
		}},
		{"the tool finished and the next request is on show", func(r *rig) []Effect {
			done := event(1, wire.KindResolved)
			done.Fingerprint = "fp1"
			out := append(r.ask(1, 2), r.Event(r.now, hub, done)...)
			r.Shown(r.now, r.tag())
			return out
		}},
		{"the hook went away and the next request is on show", func(r *rig) []Effect {
			out := append(r.ask(1, 2), r.Gone(r.now, ref(1))...)
			r.Shown(r.now, r.tag())
			return out
		}},
		{"the turn was interrupted and the agent asks again", func(r *rig) []Effect {
			out := append(r.send(1, wire.KindInterrupted), r.ask(1, 2)...)
			r.Shown(r.now, r.tag())
			return out
		}},
		{"the next session of the process took over the key", func(r *rig) []Effect {
			next := event(2, wire.KindAsk)
			next.PID = 1001
			out := append(r.send(1, wire.KindEnd), r.Event(r.now, hub, next)...)
			r.Shown(r.now, r.tag())
			return out
		}},
		{"the same id was asked again", func(r *rig) []Effect { return r.ask(1, 1) }},
		{"the pad connected again", func(r *rig) []Effect { return r.Pad(r.now, PadStatus{Connected: true}) }},
		{"the pad was gone for a moment", func(r *rig) []Effect {
			return append(r.Pad(r.now, PadStatus{}), r.Pad(r.now, PadStatus{Connected: true})...)
		}},
		{"a simulated pad took its place", func(r *rig) []Effect {
			return r.Pad(r.now, PadStatus{Connected: true, Simulated: true})
		}},
		{"nothing shows the request any more", func(r *rig) []Effect { r.Hidden(r.now); return nil }},
		{"it was covered for a moment", func(r *rig) []Effect {
			r.Hidden(r.now)
			r.Shown(r.now, r.tag())
			return nil
		}},
		{"its time ran out", func(r *rig) []Effect { r.wait(9 * time.Minute); return r.Tick(r.now) }},
		{"its time ran out without a tick", func(r *rig) []Effect { r.wait(9 * time.Minute); return nil }},
		{"agentdeck stopped", func(r *rig) []Effect { return r.Close(r.now) }},
	} {
		for gesture, controls := range map[string]Gesture{
			"hold": {Hold: "approve"},
			"tap":  {Tap: "approve", Hold: "forget_session"},
		} {
			t.Run(tt.name+", "+gesture, func(t *testing.T) {
				r := showing(t, requireView, func(o *Options) { o.Controls["c2"] = controls })
				got := answers{}
				got.add(r.run(100 * time.Millisecond))
				got.add(r.down("c2"))
				got.add(r.run(200 * time.Millisecond))
				got.add(tt.change(r))
				if gesture == "hold" {
					got.add(r.run(500 * time.Millisecond))
				}
				got.add(r.up("c2"))
				if tt.name == unchanged {
					if len(got[ref(1)]) != 1 || got[ref(1)][0] != wire.Allow {
						t.Errorf("the press gave %q", got[ref(1)])
					}
					return
				}
				got.add(r.Close(r.now))
				got.wantUndecided(t)
				if strings.Contains(r.states(), string(StateAsking)) {
					t.Error("a request is still held after closing")
				}
			})
		}
	}
}

func TestSameRequestIDFromTwoComputers(t *testing.T) {
	r := newRig(t)
	r.ask(1, 1)
	r.Event(r.now, laptop, event(1, wire.KindAsk))
	remote := RequestRef{"laptop", requestID(1)}

	r.tap("a2")
	r.wait(MinShown)
	r.want(r.down("c2"), Answer{remote, wire.Allow})
	r.wantStates("aw----")
	r.Gone(r.now, remote) // its connection closes after the answer
	r.wantStates("aw----")

	r.tap("a1")
	r.wait(MinShown)
	r.want(r.down("c2"), allowed(1))
	r.want(r.Close(r.now))
}

func TestRequestIDUsedAgainAfterAnAnswer(t *testing.T) {
	r := showing(t)
	old := r.tag()
	r.want(r.down("c2"), allowed(1))
	r.want(r.ask(1, 1))
	r.want(r.down("c2"), Nope{}) // not on show for long enough yet
	r.wait(MinShown)
	r.want(r.Input(r.now, Input{Control: "c2", Kind: Down, Tag: old}), Nope{})
	r.want(r.down("c2"), allowed(1))
	r.want(r.Close(r.now))
}

func TestShownForTheRequestBefore(t *testing.T) {
	r := showing(t, requireView)
	old := r.tag()
	r.ask(1, 2)
	r.want(r.down("c2"), allowed(1))
	r.Shown(r.now, old) // the news was on its way
	r.wait(time.Minute)
	r.want(r.down("c2"), Nope{})
	r.Shown(r.now, r.tag())
	r.wait(MinShown)
	r.want(r.down("c2"), allowed(2))
}

func TestImpossibleAges(t *testing.T) {
	byHolding := func(o *Options) { o.Controls["kp"] = Gesture{Hold: "approve"} }
	for _, age := range []time.Duration{
		math.MinInt64, -time.Hour, -1, MaxPressAge + 1, time.Hour, math.MaxInt64,
	} {
		r := showing(t, byHolding)
		input := func(c Control, kind InputKind) []Effect {
			return r.Input(r.now, Input{Control: c, Kind: kind, Steps: 1, Tag: r.tag(), Age: age})
		}
		r.want(input("c2", Down), Nope{})
		r.want(input("kl", Turn), Nope{})

		r.want(input("kp", Down), Nope{})
		r.want(r.run(time.Second)) // the press must not count as begun
		r.want(r.up("kp"))

		r.want(r.down("kp"))
		r.want(r.run(500 * time.Millisecond))
		r.want(input("kp", Up), Nope{})
		r.want(r.run(time.Second))
		r.want(r.Close(r.now), noDecision(1))
	}
}

func TestClockJumps(t *testing.T) {
	t.Run("back", func(t *testing.T) {
		r := showing(t)
		r.wait(-time.Hour)
		r.want(r.down("c2"), Nope{})
		r.want(r.Tick(r.now))
		r.wait(time.Second)
		r.want(r.down("c2"), Nope{})
		r.want(r.Close(r.now), noDecision(1))
	})
	t.Run("ahead", func(t *testing.T) {
		r := showing(t)
		r.wait(9 * time.Minute)
		r.want(r.down("c2"), Nope{})
		r.want(r.Tick(r.now), noDecision(1))
	})
}

// While the program is held up, for example by a busy computer or a short
// sleep, the release of a control waits in line. A tap must not turn into a
// hold because of that.
func TestTapWhileTheProgramIsHeldUp(t *testing.T) {
	setup := func(t *testing.T) *rig {
		r := showing(t, func(o *Options) { o.Controls["c2"] = Gesture{Hold: "approve"} })
		r.run(50 * time.Millisecond)
		return r
	}
	for _, c := range []Control{"c2", "c3", "a1"} { // approve, to_screen and forget_session
		t.Run(string(c)+", the tick comes first", func(t *testing.T) {
			r := setup(t)
			r.want(r.down(c))
			r.wait(700 * time.Millisecond)
			r.want(r.Tick(r.now), Nope{Key: agentKey(c)})
			r.want(r.Input(r.now, Input{Control: c, Kind: Up, Age: MaxPressAge}))
			r.want(r.run(time.Second))
			r.wantStates("a-----")
		})
		t.Run(string(c)+", the release comes first", func(t *testing.T) {
			r := setup(t)
			r.want(r.down(c))
			r.wait(700 * time.Millisecond)
			r.want(r.up(c), Nope{Key: agentKey(c)})
			r.want(r.run(time.Second))
			r.wantStates("a-----")
		})
	}
	t.Run("a short pause does no harm", func(t *testing.T) {
		r := setup(t)
		r.down("c2")
		r.run(400 * time.Millisecond)
		r.wait(tickLate)
		r.want(r.Tick(r.now), allowed(1))
	})
	t.Run("a control that stays down counts after the pause", func(t *testing.T) {
		r := setup(t)
		r.down("c2")
		r.wait(400 * time.Millisecond)
		r.want(r.Tick(r.now))
		r.want(r.run(200*time.Millisecond), allowed(1))
	})
}

// The pad's release is the first barrier. The press itself is checked as well.
func TestSimulatedPadWithARequestStillHeld(t *testing.T) {
	r := showing(t)
	r.pad.Simulated = true
	r.want(r.down("c2"), Nope{})
	r.pad.Simulated = false
	r.want(r.down("c2"), allowed(1))
}

func TestPressAtTheMomentARequestComesUp(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Controls["jp"] = Gesture{Tap: "to_screen"} })
	r.ask(1, 1)
	r.tap("a1")
	r.want(r.down("jp"), Nope{})
	r.wait(time.Millisecond)
	r.want(r.down("jp"), noDecision(1))
}

func TestTwoControlsApprove(t *testing.T) {
	r := showing(t, func(o *Options) { o.Controls["c4"] = Gesture{Tap: "approve"} })
	r.ask(1, 2)
	press := func(c Control, tag string) []Effect {
		return r.Input(r.now, Input{Control: c, Kind: Down, Tag: tag})
	}
	r.want(press("c2", "tag1"), allowed(1))
	r.want(press("c4", "tag1"), Nope{})
	r.want(press("c4", "tag2"), Nope{})
	r.want(r.Close(r.now), noDecision(2))
}

func TestFirstRequestClosesRightBeforeThePress(t *testing.T) {
	r := showing(t)
	r.ask(1, 2)
	done := event(1, wire.KindResolved)
	done.Fingerprint = "fp1"
	r.want(r.Event(r.now, hub, done), noDecision(1))
	for _, tag := range []string{"tag1", "tag2"} {
		r.want(r.Input(r.now, Input{Control: "c2", Kind: Down, Tag: tag}), Nope{})
	}
	r.wantStates("a-----")
	r.want(r.Close(r.now), noDecision(2))
}

func TestApproveByDoublePress(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Controls["a1"] = Gesture{Double: "approve"} })
	r.ask(1, 1)
	r.want(r.tap("a1")) // selects, so the request has only just come up
	r.want(r.tap("a1"), Nope{Key: 1})
	r.wait(time.Second)
	r.want(r.tap("a1"))
	r.want(r.tap("a1"), allowed(1))
}

// While waiting at the screen there is nothing the pad could approve.
func TestApproveWhileWaitingAtTheScreen(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Controls["kp"] = Gesture{TapWaiting: "approve"} })
	r.send(1, wire.KindScreenWait)
	r.tap("a1")
	r.wait(MinShown)
	r.want(r.tap("kp"), Nope{})
}

func TestPermissionTakenAway(t *testing.T) {
	r := newRig(t)
	remote := func(n int) Answer { return Answer{Request: RequestRef{"laptop", requestID(n)}} }
	r.ask(1, 1)
	r.Event(r.now, laptop, event(2, wire.KindAsk))
	r.Event(r.now, laptop, event(3, wire.KindAsk))
	r.tap("a2")
	r.wait(MinShown)

	laptop := Peer{Name: "laptop"}
	r.want(r.Event(r.now, laptop, event(4, wire.KindWorking)), remote(2), remote(3))
	r.want(r.down("c2"), Nope{})
	r.wantStates("assw--")
	r.want(r.Event(r.now, laptop, event(4, wire.KindAsk)), remote(4))
	r.want(r.Close(r.now), noDecision(1))
}

func TestPermissionTakenAwayWithTheSameRequest(t *testing.T) {
	r := newRig(t)
	r.Event(r.now, laptop, event(1, wire.KindAsk))
	got := r.Event(r.now, Peer{Name: "laptop"}, event(1, wire.KindAsk))
	r.want(got, Answer{Request: RequestRef{"laptop", requestID(1)}})
	r.want(r.Close(r.now))
}

func TestMoreThanSixSessionsWait(t *testing.T) {
	r := newRig(t)
	for n := 1; n <= Keys; n++ {
		r.want(r.ask(n, n))
	}
	r.wait(time.Second)
	r.want(r.ask(7, 7), noDecision(7))
	r.wait(time.Second)
	r.want(r.ask(8, 8), noDecision(8))
	r.wantStates("aaaaaa")
	r.wantKeys(map[int]int{1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6, 7: 0, 8: 0})
	if got := r.View(r.now).Waiting; got != 8 {
		t.Errorf("%d waiting, want 8", got)
	}

	r.want(r.send(2, wire.KindEnd), noDecision(2))
	r.wantStates("asaaaa")
	r.wantKeys(map[int]int{7: 2, 8: 0})
	r.tap("a2")
	r.wait(MinShown)
	r.want(r.down("c2"), Nope{}) // the agent asks about this one itself
	r.want(r.ask(7, 9))
	r.wait(MinShown)
	r.want(r.down("c2"), allowed(9))
}

// A press on an agent key is about the session that was there when it began.
func TestKeyMovesToAnotherSessionWhileHeld(t *testing.T) {
	r := full(t)
	r.send(3, wire.KindInterrupted)
	r.down("a3")
	r.want(r.ask(7, 7))
	r.wantKeys(map[int]int{3: 0, 7: 3})
	r.want(r.run(600*time.Millisecond), Nope{Key: 3})
	r.wantStates("wwawww")
}

func TestRestoredSessionHasNothingToApprove(t *testing.T) {
	r := newRig(t, requireView)
	r.Restore(r.now, []Saved{
		{Ref: SessionRef{Tool: wire.Claude, ID: sessionID(1)}, Key: 1, State: StateAsking},
		{Ref: SessionRef{Tool: wire.Claude, ID: sessionID(2)}, Key: -1, State: StateScreen, Folder: `C:\Users\you\web-shop`},
	})
	r.wantStates("ss----")
	r.tap("a1")
	r.Shown(r.now, "")
	r.wait(MinShown)
	r.want(r.tap("c2"), Nope{})
	if got := r.Save()[1].Folder; got != "web-shop" {
		t.Errorf("folder %q", got)
	}
}
