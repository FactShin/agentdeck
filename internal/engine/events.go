package engine

import (
	"slices"
	"time"

	"agentdeck/internal/wire"
)

// turnStates holds the events that begin or end a turn.
var turnStates = map[wire.Kind]State{
	wire.KindPrompt:      StateWorking,
	wire.KindDone:        StateDone,
	wire.KindError:       StateError,
	wire.KindInterrupted: StateIdle,
}

// Event handles one message from a hook. A permission request is either held
// or answered at once with NoDecision.
func (e *Engine) Event(now time.Time, from Peer, ev wire.Event) []Effect {
	out := e.event(now, from, ev)
	if !from.MayApprove {
		// The user may have taken the permission away while requests were held.
		out = append(out, e.releaseFrom(from.Name)...)
	}
	e.settle(now)
	return out
}

func (e *Engine) event(now time.Time, from Peer, ev wire.Event) []Effect {
	if ev.Request != nil {
		// An answer is addressed by id, so with two connections for one id it
		// could reach the wrong one. Neither gets a decision.
		if s, r := e.request(RequestRef{from.Name, ev.Request.ID}); r != nil {
			return s.toScreen(func(other *request) bool { return other == r })
		}
	}
	if e.closed || ev.Validate() != nil {
		return refuse(from, ev)
	}

	ref := SessionRef{Machine: from.Name, Tool: ev.Tool, ID: ev.Session}
	s := e.find(ref)
	if s == nil {
		comesBack := ev.Kind == wire.KindStart || ev.Kind == wire.KindPrompt
		if ev.Kind == wire.KindEnd || !comesBack && e.justEnded(now, ref) {
			return refuse(from, ev)
		}
		if from.Name != "" && e.sessionsFrom(from.Name) >= maxPerComputer {
			return refuse(from, ev)
		}
		s = e.add(now, ref, ev.PID)
		if ev.Kind == wire.KindStart {
			s.base = StateIdle
		}
	}
	s.update(now, ev)

	switch ev.Kind {
	case wire.KindStart:
		// Only a new session starts idle. For a known one this is compaction.
		return nil
	case wire.KindEnd:
		return e.end(now, s)
	}
	if state, ok := turnStates[ev.Kind]; ok {
		// A computer repeats its last event when its link comes back. The user
		// may have looked at the result already.
		if ev.Kind == s.turnKind && !ev.At.IsZero() && ev.At.Equal(s.turnAt) {
			return nil
		}
		s.turnKind, s.turnAt = ev.Kind, ev.At
		return s.turn(ev.Kind, state)
	}

	if s.isLate(ev.At) {
		if ev.Kind == wire.KindAsk && s.base == StateWorking {
			// The turn goes on, so the agent now asks by itself.
			s.onScreen = append(s.onScreen, callOf(ev))
		}
		return refuse(from, ev)
	}
	switch ev.Kind {
	case wire.KindAsk:
		return e.ask(now, from, s, ev)
	case wire.KindWorking:
		s.active(ev.Agent)
	case wire.KindResolved:
		s.active(ev.Agent)
		return s.resolve(ev)
	case wire.KindScreenWait:
		// Without a fingerprint this is only a reminder, usually about the
		// request that is already open.
		if ev.Fingerprint != "" || !s.needsUser() {
			s.waiting[ev.Agent] = true
		}
	case wire.KindModelFailed:
		s.failedAt = now
	case wire.KindModelOK:
		s.failedAt = time.Time{}
		if s.base == StateError {
			s.base = StateWorking
		}
	}
	return nil
}

// refuse answers a request that can't be held. Other events need no answer.
func refuse(from Peer, ev wire.Event) []Effect {
	if ev.Request == nil {
		return nil
	}
	return []Effect{Answer{Request: RequestRef{from.Name, ev.Request.ID}, Decision: wire.NoDecision}}
}

// resolve closes one open request for a finished tool call. Equal calls have
// equal fingerprints, so it prefers the one the agent asked about itself: a
// call that is still held on the pad may not have run yet.
//
// Subagents can make equal calls at the same time. Neither tool promises that
// a request names its agent, so a missing name fits any agent, but only if no
// open request fits exactly.
func (s *session) resolve(ev wire.Event) []Effect {
	if ev.Fingerprint == "" {
		return nil
	}
	for _, sameAgent := range []func(a, b string) bool{
		func(a, b string) bool { return a == b },
		func(a, b string) bool { return a == "" || b == "" },
	} {
		ended := func(c call) bool {
			return c.fingerprint == ev.Fingerprint && sameAgent(c.agent, ev.Agent) && !madeBefore(ev.At, c.asked)
		}
		if i := slices.IndexFunc(s.onScreen, ended); i >= 0 {
			s.onScreen = slices.Delete(s.onScreen, i, i+1)
			return nil
		}
		for _, r := range s.held {
			if ended(r.call) {
				s.drop(r)
				return []Effect{Answer{Request: r.ref, Decision: wire.NoDecision}}
			}
		}
	}
	return nil
}
