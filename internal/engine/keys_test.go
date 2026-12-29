package engine

import (
	"testing"
	"time"

	"agentdeck/internal/wire"
)

// full returns a rig whose six keys hold sessions 1 to 6, all working.
func full(t *testing.T) *rig {
	r := newRig(t)
	for n := 1; n <= Keys; n++ {
		r.send(n, wire.KindWorking)
		r.wait(time.Second)
	}
	return r
}

func (r *rig) wantKeys(want map[int]int) {
	r.t.Helper()
	for session, key := range want {
		if got := r.keyOf(session); got != key {
			r.t.Errorf("session %d has key %d, want %d", session, got, key)
		}
	}
}

func TestLowestFreeKey(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindStart)
	r.send(2, wire.KindStart)
	r.send(3, wire.KindStart)
	r.send(2, wire.KindEnd)
	r.wait(time.Minute)
	r.send(4, wire.KindStart)
	r.send(5, wire.KindStart)
	r.wantKeys(map[int]int{1: 1, 2: 0, 3: 3, 4: 2, 5: 4})
}

func TestBumping(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(*rig)
		loses int // the session that has to give up its key, or 0
	}{
		{"nothing can be moved", func(*rig) {}, 0},
		{"longest idle", func(r *rig) {
			r.send(4, wire.KindInterrupted)
			r.wait(time.Second)
			r.send(2, wire.KindInterrupted)
		}, 4},
		{"idle before done before error", func(r *rig) {
			r.send(1, wire.KindError)
			r.wait(time.Second)
			r.send(2, wire.KindDone)
			r.wait(time.Second)
			r.send(3, wire.KindInterrupted)
		}, 3},
		{"done before error", func(r *rig) {
			r.send(1, wire.KindError)
			r.wait(time.Second)
			r.send(2, wire.KindDone)
		}, 2},
		{"error at last", func(r *rig) { r.send(5, wire.KindError) }, 5},
		{"compaction does not make a session less idle", func(r *rig) {
			r.send(4, wire.KindInterrupted)
			r.wait(time.Second)
			r.send(2, wire.KindInterrupted)
			r.wait(time.Second)
			r.send(4, wire.KindStart)
		}, 4},
		{"never the selected one", func(r *rig) {
			r.send(1, wire.KindDone)
			r.tap("a1")
		}, 0},
		{"never one that waits at the screen", func(r *rig) { r.send(1, wire.KindScreenWait) }, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := full(t)
			tt.setup(r)
			r.wait(time.Second)
			r.send(7, wire.KindWorking)
			if got := r.keyOf(7); got != 0 {
				t.Fatalf("a session that needs nobody took key %d", got)
			}
			got := r.ask(7, 7)
			if tt.loses == 0 {
				r.want(got, noDecision(7))
				r.wantKeys(map[int]int{1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6, 7: 0})
				if r.View(r.now).Waiting == 0 {
					t.Error("a waiting session without a key is not counted")
				}
				return
			}
			r.want(got)
			r.wantKeys(map[int]int{7: tt.loses, tt.loses: 0})
		})
	}
}

func TestWaitingSessionTakesAKeyWhenOneGetsQuiet(t *testing.T) {
	r := full(t)
	r.send(7, wire.KindScreenWait)
	r.wait(time.Second)
	r.send(8, wire.KindScreenWait)
	r.wantKeys(map[int]int{7: 0, 8: 0})
	r.send(3, wire.KindDone)
	r.wantKeys(map[int]int{7: 3, 8: 0, 3: 0})
}

func TestFreedKey(t *testing.T) {
	t.Run("a waiting session comes first", func(t *testing.T) {
		r := full(t)
		r.send(7, wire.KindScreenWait)
		r.send(8, wire.KindWorking)
		r.wait(time.Second)
		r.send(9, wire.KindWorking)
		r.send(2, wire.KindEnd)
		r.wantKeys(map[int]int{7: 2, 8: 0, 9: 0})
	})
	t.Run("then the most recently active", func(t *testing.T) {
		r := full(t)
		for _, n := range []int{7, 8, 9, 8} {
			r.wait(time.Second)
			r.send(n, wire.KindWorking)
		}
		r.send(2, wire.KindEnd)
		r.wait(takeoverWithin + time.Millisecond)
		r.Tick(r.now)
		r.wantKeys(map[int]int{7: 0, 8: 2, 9: 0})
	})
	t.Run("at once when the user forgets a session", func(t *testing.T) {
		r := full(t)
		r.send(7, wire.KindWorking)
		r.want(r.hold("a3"))
		r.wantKeys(map[int]int{3: 0, 7: 3})
	})
}

func TestNextSessionOfTheSameProcessTakesTheKey(t *testing.T) {
	next := func(pid int) wire.Event {
		ev := event(9, wire.KindStart)
		ev.PID = pid
		return ev
	}
	for _, tt := range []struct {
		name  string
		from  Peer
		pid   int
		after time.Duration
		want  int
	}{
		{"in time", hub, 1003, takeoverWithin, 3},
		{"too late", hub, 1003, takeoverWithin + time.Millisecond, 1},
		{"another process", hub, 1099, 0, 1},
		{"unknown process", hub, 0, 0, 1},
		{"the same number on another computer", laptop, 1003, 0, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			for n := 1; n <= 3; n++ {
				r.send(n, wire.KindWorking)
			}
			r.tap("a3")
			ev := event(1, wire.KindEnd)
			ev.PID = 0 // the session's own number still counts
			r.Event(r.now, hub, ev)
			r.send(3, wire.KindEnd)
			r.wait(tt.after)
			r.Event(r.now, tt.from, next(tt.pid))
			r.wantKeys(map[int]int{9: tt.want})

			selected := 0
			if tt.want == 3 {
				selected = 3
			}
			if got := r.View(r.now).Selected; got != selected {
				t.Errorf("selected %d, want %d", got, selected)
			}
		})
	}
	t.Run("before a quiet session without a key", func(t *testing.T) {
		r := full(t)
		r.send(7, wire.KindWorking)
		r.send(3, wire.KindEnd)
		r.wantKeys(map[int]int{7: 0})
		r.Event(r.now, hub, next(1003))
		r.wantKeys(map[int]int{7: 0, 9: 3})
	})
}

func TestSameSessionIDOnTwoComputers(t *testing.T) {
	r := newRig(t)
	r.send(1, wire.KindWorking)
	r.Event(r.now, laptop, event(1, wire.KindDone))
	codex := event(1, wire.KindStart)
	codex.Tool = wire.Codex
	r.Event(r.now, hub, codex)
	r.wantStates("wdi---")
	if tool := r.View(r.now).Keys[2].Tool; tool != wire.Codex {
		t.Errorf("key 3 shows tool %q", tool)
	}
}
