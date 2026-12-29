package engine

import (
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

func holdsSpace(o *Options) {
	o.GuardKeys = true
	o.Controls["c5"] = Gesture{WhileHeld: "key:Space"}
}

// Space held down for dictation must not answer the prompt that appears.
func TestHeldKeyIsLetGoWhenAPromptAppears(t *testing.T) {
	r := newRig(t, holdsSpace)
	r.send(1, wire.KindWorking)
	r.want(r.down("c5"), SendKeys{Chord: "Space", Hold: true, Control: "c5"})
	r.want(r.run(time.Second))
	r.want(r.ask(1, 1))
	r.want(r.run(time.Second), ReleaseKeys{Control: "c5"})
	r.want(r.up("c5"))
	r.want(r.down("c5"), Nope{})
}

func TestHeldKeyThatAnswersNothingStaysDown(t *testing.T) {
	r := newRig(t, func(o *Options) { o.GuardKeys = true })
	r.down("c5") // F13
	r.ask(1, 1)
	r.want(r.run(time.Second))
}

func TestReleasedKeyIsNotReleasedAgain(t *testing.T) {
	r := newRig(t, holdsSpace)
	r.down("c5")
	r.up("c5")
	r.ask(1, 1)
	r.want(r.run(time.Second))

	r = newRig(t, holdsSpace)
	r.down("c5")
	r.Pad(r.now, PadStatus{})
	r.Pad(r.now, PadStatus{Connected: true}) // forgot what it held
	r.ask(1, 1)
	r.want(r.run(time.Second))
}

func TestRequestThatNothingCanShow(t *testing.T) {
	r := newRig(t, requireView)
	r.ask(1, 1)
	r.ask(1, 2)
	tag := r.HeldTag(ref(2))
	if s := r.Held(tag); s == nil || s.Tag != tag || s.Request.ID != requestID(2) || s.Session.Folder != "app-1" {
		t.Fatalf("got %+v", s)
	}
	r.want(r.CannotShow(r.now, "tag99"))
	r.want(r.CannotShow(r.now, tag), Answer{Request: ref(2)})
	r.want(r.CannotShow(r.now, tag))
	if r.Held(tag) != nil || r.HeldTag(ref(2)) != "" || r.HeldTag(ref(1)) == "" {
		t.Error("the wrong request was released")
	}
	r.wantStates("a-----")

	any := newRig(t)
	any.ask(1, 1)
	any.want(any.CannotShow(any.now, any.HeldTag(ref(1))))
}

func TestForgetAComputer(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindWorking)
	r.Event(r.now, laptop, event(2, wire.KindWorking))
	r.Event(r.now, laptop, event(3, wire.KindAsk))
	r.wantStates("wwa---")
	r.want(r.Forget(r.now, "laptop"), Answer{Request: RequestRef{"laptop", requestID(3)}})
	r.wantStates("w-----")
}

func TestOneComputerCannotFillTheList(t *testing.T) {
	r := newRig(t)
	for n := range 200 {
		r.Event(r.now, laptop, event(n, wire.KindWorking))
	}
	if got := len(r.Save()); got != maxPerComputer {
		t.Errorf("%d sessions", got)
	}
	r.want(r.Event(r.now, laptop, event(300, wire.KindAsk)), Answer{Request: RequestRef{"laptop", requestID(300)}})
	r.want(r.Event(r.now, laptop, event(3, wire.KindDone)))
	r.send(400, wire.KindStart)
	if got := len(r.Save()); got != maxPerComputer+1 {
		t.Errorf("%d sessions with one of the hub's own", got)
	}
}

// The name on the card must not change under the user's eyes.
func TestNameStaysWhileARequestIsOpen(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindWorking) // tells the folder of a command, so any prompt may correct it
	sub := event(1, wire.KindAsk)
	sub.Agent = "sub1"
	r.Event(r.now, hub, sub)
	r.tap("a1")
	prompt := event(1, wire.KindPrompt)
	prompt.Cwd = "/home/you/other"
	r.Event(r.now, hub, prompt)
	if s := r.View(r.now).Showing; s.Tag == "" || s.Session.Folder != "app-1" {
		t.Errorf("shows %+v", s)
	}
	r.Gone(r.now, ref(1))
	r.Event(r.now, hub, prompt)
	if s := r.View(r.now).Showing; s.Session.Folder != "other" {
		t.Errorf("later shows %+v", s)
	}
}

func TestDetailNamesAnUncertainFolder(t *testing.T) {
	detail := func(r *rig, cwd string) string {
		ev := event(1, wire.KindAsk)
		ev.Cwd = cwd
		r.Event(r.now, hub, ev)
		return r.Held(r.HeldTag(ref(1))).Request.Detail
	}
	started := func(cwd string) *rig {
		r := newRig(t)
		ev := event(1, wire.KindStart)
		ev.Cwd = cwd
		r.Event(r.now, hub, ev)
		return r
	}
	restored := newRig(t)
	restored.Restore(restored.now, []Saved{{Ref: SessionRef{Tool: wire.Claude, ID: sessionID(1)}, Key: 1, State: StateIdle, Folder: "web-shop"}})
	for _, tt := range []struct {
		name string
		r    *rig
		cwd  string
		want string
	}{
		{"the session's folder", started("/home/you/web-shop"), "/home/you/web-shop", ""},
		{"another folder", started("/home/you/web-shop"), "/etc", "In /etc:\n"},
		{"the top folder has no name", started("/"), "/", "In /:\n"},
		{"after a restart only the name is known", restored, "/tmp/web-shop", "In /tmp/web-shop:\n"},
		{"line breaks in a name", started("/home/you/web-shop"), "/tmp/a:\n\nls\u2028", `In /tmp/a:\u000a\u000als\u2028:` + "\n"},
	} {
		if got := detail(tt.r, tt.cwd); got != tt.want+"go test ./..." {
			t.Errorf("%s: %q", tt.name, strings.ReplaceAll(got, "\n", "|"))
		}
	}
}
