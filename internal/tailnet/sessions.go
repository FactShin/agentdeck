package tailnet

import (
	"cmp"
	"slices"
	"time"

	"agentdeck/internal/wire"
)

// sessions remembers the latest state of each session on this computer. The hub
// may have missed events or been restarted, so a new link starts with all of
// them. Each keeps the time its hook gave it, because that is how the hub tells
// a repeated event from a new one.
//
// A request is remembered only as a session that waits at the screen. That is
// what it becomes when a link drops, and it can never be asked again.
type sessions struct {
	byKey map[sessionKey]*lastState
	count uint64
}

type sessionKey struct {
	tool wire.Tool
	id   string
}

type lastState struct {
	ev    wire.Event
	order uint64 // higher is more recent
	at    time.Time
}

func (s *sessions) record(ev wire.Event, now time.Time) {
	key := sessionKey{ev.Tool, ev.Session}
	old := s.byKey[key]
	if old != nil && old.ev.Kind == wire.KindEnd {
		old = nil
	}
	if old == nil {
		ev = firstState(ev)
	} else {
		ev = nextState(old.ev, ev)
	}
	s.count++
	if s.byKey == nil {
		s.byKey = map[sessionKey]*lastState{}
	}
	s.byKey[key] = &lastState{ev: ev, order: s.count, at: now}
	if len(s.byKey) > maxSessions {
		s.dropOne()
	}
}

// firstState turns the first event of a session into the state it is in.
func firstState(ev wire.Event) wire.Event {
	ev.Request = nil
	switch ev.Kind {
	case wire.KindAsk:
		ev.Kind = wire.KindScreenWait
	case wire.KindModelOK, wire.KindResolved:
		ev.Kind = wire.KindWorking
	}
	return ev
}

// nextState returns the state after ev, which can be the old one.
func nextState(old, ev wire.Event) wire.Event {
	if ev.Cwd == "" {
		ev.Cwd = old.Cwd
	}
	if ev.PID == 0 {
		ev.PID = old.PID
	}
	keep := false
	switch ev.Kind {
	case wire.KindStart:
		keep = true // compaction reports a start as well
	case wire.KindModelOK:
		keep = old.Kind != wire.KindModelFailed
	case wire.KindResolved:
		switch old.Kind {
		case wire.KindDone, wire.KindError, wire.KindInterrupted:
			keep = true
		case wire.KindScreenWait: // unless it was another tool that finished
			keep = old.Fingerprint != "" && old.Fingerprint != ev.Fingerprint
		}
	}
	if keep {
		old.Cwd, old.PID = ev.Cwd, ev.PID
		return old
	}
	return firstState(ev)
}

// withProcess lists the open sessions whose process is known.
func (s *sessions) withProcess() []wire.Event {
	var out []wire.Event
	for _, last := range s.byKey {
		if last.ev.PID != 0 && last.ev.Kind != wire.KindEnd {
			out = append(out, last.ev)
		}
	}
	return out
}

// answered notes that the hub decided a request, so its session goes on.
func (s *sessions) answered(r *heldRequest) {
	last := s.byKey[sessionKey{r.tool, r.session}]
	if last != nil && last.ev.Kind == wire.KindScreenWait && last.ev.Fingerprint == r.fingerprint {
		last.ev.Kind = wire.KindWorking
	}
}

// dropOne makes room, first from ended sessions and then from quiet ones.
func (s *sessions) dropOne() {
	var drop sessionKey
	var worst *lastState
	for key, last := range s.byKey {
		if worst == nil || olderThan(last, worst) {
			drop, worst = key, last
		}
	}
	delete(s.byKey, drop)
}

func olderThan(a, b *lastState) bool {
	if aEnded, bEnded := a.ev.Kind == wire.KindEnd, b.ev.Kind == wire.KindEnd; aEnded != bEnded {
		return aEnded
	}
	return a.order < b.order
}

// replay lists one event per session for a new link, the quietest first. It
// forgets sessions that have ended, once reported, and sessions that have been
// quiet for forgetAfter. A long turn can be quiet, so a working session stays
// while its process is known. endDead removes it when that is gone.
func (s *sessions) replay(now time.Time, forgetAfter time.Duration) []wire.Event {
	var list []*lastState
	for key, last := range s.byKey {
		working := (last.ev.Kind == wire.KindWorking || last.ev.Kind == wire.KindPrompt) && last.ev.PID != 0
		quiet := now.Sub(last.at) > forgetAfter && !working
		if quiet || last.ev.Kind == wire.KindEnd {
			delete(s.byKey, key)
		}
		if !quiet {
			list = append(list, last)
		}
	}
	slices.SortFunc(list, func(a, b *lastState) int { return cmp.Compare(a.order, b.order) })
	events := make([]wire.Event, len(list))
	for i, last := range list {
		events[i] = last.ev
	}
	return events
}
