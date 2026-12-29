package tailnet

import (
	"fmt"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

func TestSettledState(t *testing.T) {
	const (
		start, working, asks  = wire.KindStart, wire.KindWorking, wire.KindAsk
		done, failed, fine    = wire.KindDone, wire.KindModelFailed, wire.KindModelOK
		screen, resolved, end = wire.KindScreenWait, wire.KindResolved, wire.KindEnd
	)
	for _, c := range []struct {
		kinds []wire.Kind
		want  wire.Kind
	}{
		{[]wire.Kind{start}, start},
		{[]wire.Kind{start, working, done}, done},
		{[]wire.Kind{working, start}, working}, // compaction
		{[]wire.Kind{asks}, screen},
		{[]wire.Kind{asks, resolved}, working},
		{[]wire.Kind{done, resolved}, done},
		{[]wire.Kind{resolved}, working},
		{[]wire.Kind{failed}, failed},
		{[]wire.Kind{failed, fine}, working},
		{[]wire.Kind{done, fine}, done},
		{[]wire.Kind{done, end}, end},
		{[]wire.Kind{end, start}, start},
	} {
		var s sessions
		now := time.Now()
		for _, k := range c.kinds {
			ev := event("a", k)
			if k == asks {
				ev = ask("a", 1)
			}
			if k == resolved {
				ev.Fingerprint = "call-1"
			}
			s.record(ev, now)
		}
		got := s.replay(now, time.Hour)
		if len(got) != 1 || got[0].Kind != c.want || got[0].Request != nil {
			t.Errorf("%v: got %+v, want %s", c.kinds, got, c.want)
		}
		if err := got[0].Validate(); err != nil {
			t.Errorf("%v: replays a bad event: %v", c.kinds, err)
		}
	}
}

func TestAnotherToolFinishing(t *testing.T) {
	var s sessions
	s.record(ask("a", 1), time.Now())
	other := event("a", wire.KindResolved)
	other.Fingerprint = "call-2"
	s.record(other, time.Now())
	mine := event("a", wire.KindResolved)
	mine.Fingerprint = "call-1"
	if got := s.replay(time.Now(), time.Hour); got[0].Kind != wire.KindScreenWait {
		t.Fatalf("another tool ended the wait: %+v", got)
	}
	s.record(mine, time.Now())
	if got := s.replay(time.Now(), time.Hour); got[0].Kind != wire.KindWorking {
		t.Fatalf("the tool itself did not end the wait: %+v", got)
	}
}

func TestReplayIsBoundedAndInOrder(t *testing.T) {
	var s sessions
	now := time.Now()
	for i := range maxSessions {
		s.record(event(fmt.Sprint(i), wire.KindWorking), now)
	}
	s.record(event("0", wire.KindDone), now) // now the most recent
	s.record(event("5", wire.KindEnd), now)  // goes first
	s.record(event("new", wire.KindStart), now)
	s.record(event("newer", wire.KindStart), now)
	got := s.replay(now, time.Hour)
	if len(got) != maxSessions {
		t.Fatalf("%d sessions, want %d", len(got), maxSessions)
	}
	if first, last := got[0].Session, got[len(got)-1].Session; first != "00000000-2" || last != "00000000-newer" {
		t.Errorf("order is %s to %s", first, last)
	}
	for _, ev := range got {
		if ev.Session == "00000000-5" || ev.Session == "00000000-1" {
			t.Errorf("%s was kept", ev.Session)
		}
	}
}

func TestReplayKeepsTheTimeOfTheHook(t *testing.T) {
	var s sessions
	done := event("a", wire.KindDone)
	done.At = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	late := event("a", wire.KindResolved) // of a tool that ran in the background
	late.At = done.At.Add(time.Second)
	s.record(done, time.Now())
	s.record(late, time.Now())
	if got := s.replay(time.Now(), time.Hour); got[0].Kind != wire.KindDone || !got[0].At.Equal(done.At) {
		t.Fatalf("got %+v", got[0])
	}
}

func TestReplayForgets(t *testing.T) {
	var s sessions
	now := time.Now()
	s.record(event("quiet", wire.KindDone), now)
	busy := event("busy", wire.KindWorking)
	busy.PID = 7
	s.record(busy, now)
	s.record(event("unknown", wire.KindWorking), now) // no process to look for
	s.record(event("over", wire.KindEnd), now)
	if got := s.replay(now, time.Hour); len(got) != 4 {
		t.Fatalf("got %d sessions, want all four", len(got))
	}
	if got := s.replay(now.Add(2*time.Hour), time.Hour); len(got) != 1 || got[0].Session != "00000000-busy" {
		t.Fatalf("later got %+v", got)
	}
}
