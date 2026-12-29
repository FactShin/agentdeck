package engine

import (
	"slices"
	"time"
)

// ended remembers a session for a few seconds, so that /clear keeps its key
// and late hooks don't bring the session back.
type ended struct {
	ref      SessionRef
	pid      int
	key      int
	selected bool
	at       time.Time
}

func (e *Engine) onKey(key int) *session {
	for _, s := range e.sessions {
		if s.key == key {
			return s
		}
	}
	return nil
}

func (e *Engine) find(ref SessionRef) *session {
	for _, s := range e.sessions {
		if s.ref == ref {
			return s
		}
	}
	return nil
}

func (e *Engine) sessionsFrom(machine string) int {
	n := 0
	for _, s := range e.sessions {
		if s.ref.Machine == machine {
			n++
		}
	}
	return n
}

// add creates a session and gives it the key of the session it follows, or
// the lowest free one.
func (e *Engine) add(now time.Time, ref SessionRef, pid int) *session {
	s := &session{ref: ref, base: StateWorking, waiting: map[string]bool{}}
	e.sessions = append(e.sessions, s)
	for i := range e.ended {
		old := &e.ended[i]
		if old.ref.Machine == ref.Machine && old.pid == pid && pid != 0 && old.key != 0 &&
			now.Sub(old.at) <= takeoverWithin && e.onKey(old.key) == nil {
			s.key = old.key
			old.key = 0
			if old.selected && e.selected == nil {
				e.selected = s
			}
			return s
		}
	}
	s.key = e.freeKey()
	return s
}

// end removes a session but remembers it for its successor.
func (e *Engine) end(now time.Time, s *session) []Effect {
	e.ended = append(e.ended, ended{ref: s.ref, pid: s.pid, key: s.key, selected: s == e.selected, at: now})
	return e.remove(s)
}

func (e *Engine) justEnded(now time.Time, ref SessionRef) bool {
	return slices.ContainsFunc(e.ended, func(old ended) bool {
		return old.ref == ref && now.Sub(old.at) <= takeoverWithin
	})
}

// remove takes a session off the pad and releases its requests.
func (e *Engine) remove(s *session) []Effect {
	out := s.reset(StateNone)
	s.key = 0
	if e.selected == s {
		e.selected = nil
	}
	e.sessions = slices.DeleteFunc(e.sessions, func(other *session) bool { return other == s })
	return out
}

// freeKey returns the lowest key without a session, or 0.
func (e *Engine) freeKey() int {
	for key := 1; key <= Keys; key++ {
		if e.onKey(key) == nil {
			return key
		}
	}
	return 0
}

// claimKey finds a key for a session that needs the user, if necessary by
// taking the key of a quiet one.
func (e *Engine) claimKey(s *session) bool {
	if s.key != 0 {
		return true
	}
	if s.key = e.freeKey(); s.key != 0 {
		return true
	}
	quiet := e.quietest()
	if quiet == nil {
		return false
	}
	s.key, quiet.key = quiet.key, 0
	return true
}

// quietest returns the session that may lose its key: idle longest, then done
// longest, then in error longest.
func (e *Engine) quietest() *session {
	for _, state := range []State{StateIdle, StateDone, StateError} {
		var oldest *session
		for _, s := range e.sessions {
			if s.key == 0 || s == e.selected || s.state() != state {
				continue
			}
			if oldest == nil || s.since.Before(oldest.since) {
				oldest = s
			}
		}
		if oldest != nil {
			return oldest
		}
	}
	return nil
}

// assignKeys gives keys to sessions without one: those that need the user
// first, longest waiting first, then the most recently active.
func (e *Engine) assignKeys() {
	for {
		var next *session
		for _, s := range e.sessions {
			if s.key == 0 && s.needsUser() && (next == nil || s.since.Before(next.since)) {
				next = s
			}
		}
		if next == nil || !e.claimKey(next) {
			break
		}
	}
	for key := 1; key <= Keys; key++ {
		if e.onKey(key) != nil || e.reserved(key) {
			continue
		}
		var next *session
		for _, s := range e.sessions {
			if s.key == 0 && (next == nil || s.lastEvent.After(next.lastEvent)) {
				next = s
			}
		}
		if next == nil {
			return
		}
		next.key = key
	}
}

// reserved reports whether a free key still waits for the next session of the
// process that had it. Only quiet sessions without a key have to respect this.
func (e *Engine) reserved(key int) bool {
	return slices.ContainsFunc(e.ended, func(old ended) bool { return old.key == key && old.pid != 0 })
}
