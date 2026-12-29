package engine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

func TestSaveAndRestore(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindDone)
	r.send(2, wire.KindWorking)
	r.ask(3, 3)
	r.send(4, wire.KindError)
	r.send(5, wire.KindScreenWait)
	r.send(2, wire.KindWorking)
	r.wantStates("dwaes-")
	saved := r.Save()

	next := newRig(t)
	next.Restore(next.now, saved)
	next.wantStates("dises-")
	next.wantKeys(map[int]int{1: 1, 2: 2, 3: 3, 4: 4, 5: 5})

	info := func(r *rig) SessionInfo { r.tap("a1"); return r.View(r.now).Showing.Session }
	got, want := info(next), info(r)
	want.Cwd = ""
	if got != want {
		t.Errorf("restored %+v, want %+v", got, want)
	}
}

// The prompt may still be on the screen, so Enter has to stay held back.
func TestRestoredPromptKeepsTheGuard(t *testing.T) {
	r := newRig(t, func(o *Options) { o.GuardKeys = true })
	r.ask(1, 1)
	next := newRig(t, func(o *Options) { o.GuardKeys = true })
	next.Restore(next.now, r.Save())
	for _, effect := range next.tap("c6") {
		if _, typed := effect.(SendKeys); typed {
			t.Error("Enter was typed while a prompt may be on the screen")
		}
	}
	next.send(1, wire.KindWorking)
	next.wantStates("w-----")
}

func TestSavedHoldsNothingPrivate(t *testing.T) {
	r := newRig(t)
	r.ask(1, 1)
	b, err := json.Marshal(r.Save())
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"go test", "Users", "code"} {
		if strings.Contains(string(b), private) {
			t.Errorf("%q is in %s", private, b)
		}
	}
}

func TestRestoreBadData(t *testing.T) {
	id := func(n int) SessionRef { return SessionRef{Tool: wire.Claude, ID: sessionID(n)} }
	r := newRig(t)
	r.Restore(r.now, []Saved{
		{Ref: id(1), Key: 2, State: StateDone},
		{Ref: id(1), Key: 3, State: StateDone}, // twice
		{Ref: id(2), Key: 2, State: StateDone}, // same key
		{Ref: id(3), Key: 99, State: 'z'},
		{Ref: SessionRef{Tool: "other", ID: sessionID(4)}, Key: 4},
		{Ref: SessionRef{Tool: wire.Claude}, Key: 5},
	})
	r.wantKeys(map[int]int{1: 2})
	r.wantStates("ddi---")
}

func TestRestoredSessionsAreForgotten(t *testing.T) {
	r := newRig(t)
	r.Restore(r.now, []Saved{{Ref: SessionRef{Tool: wire.Codex, ID: sessionID(1)}, Key: 1}})
	r.Tick(r.now)
	r.wantStates("i-----")
	r.wait(3 * time.Hour)
	r.Tick(r.now)
	r.wantStates("------")
}
