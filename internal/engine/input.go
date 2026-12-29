package engine

import (
	"slices"
	"time"

	"agentdeck/internal/wire"
)

// maxSteps limits the key presses that one knob message can cause.
const maxSteps = 24

// press is what was true when a control went down. Its action may run later,
// but it is always judged by this moment.
type press struct {
	at      time.Time
	tag     string   // the request the pad was showing
	session *session // the one the control acts on
	tap     action
}

// agentTap is the last tap on an agent key, for telling a double press.
type agentTap struct {
	session *session
	at      time.Time
}

// Input handles one physical event. A press that is too old does nothing.
func (e *Engine) Input(now time.Time, in Input) []Effect {
	if e.closed || !e.pad.Connected || !slices.Contains(controls, in.Control) {
		return nil
	}
	if turns(in.Control) != (in.Kind == Turn) {
		return nil
	}
	var out []Effect
	switch in.Kind {
	case Down:
		out = e.down(now, in)
	case Up:
		out = e.up(now, in)
	case Turn:
		out = e.turn(now, in)
	}
	e.settle(now)
	return out
}

func nope(c Control) []Effect { return []Effect{Nope{Key: agentKey(c)}} }

func recent(age time.Duration) bool { return age >= 0 && age <= MaxPressAge }

func (e *Engine) down(now time.Time, in Input) []Effect {
	delete(e.presses, in.Control)
	if !recent(in.Age) {
		return nope(in.Control)
	}
	g := e.gestures[in.Control]
	p := e.newPress(now, in)
	switch {
	case !g.whileHeld.empty():
		if e.guards(g.whileHeld) {
			return nope(in.Control)
		}
		e.typing[in.Control] = g.whileHeld
		return []Effect{SendKeys{Chord: g.whileHeld.chord, Hold: true, Control: in.Control}}
	case !g.hold.empty():
		e.presses[in.Control] = p
		return nil
	}
	return e.tap(now, in.Control, p)
}

// letGo releases keys that are still held down when a prompt appears that they
// could answer.
func (e *Engine) letGo() []Effect {
	var out []Effect
	for _, c := range controls {
		if a, held := e.typing[c]; held && e.guards(a) {
			delete(e.typing, c)
			out = append(out, ReleaseKeys{Control: c})
		}
	}
	return out
}

func (e *Engine) up(now time.Time, in Input) []Effect {
	delete(e.typing, in.Control)
	p := e.presses[in.Control]
	if p == nil {
		return nil
	}
	delete(e.presses, in.Control)
	if !recent(in.Age) {
		return nope(in.Control)
	}
	if now.Add(-in.Age).Sub(p.at) >= e.opts.HoldAfter {
		if e.heldUp(now) {
			return nope(in.Control)
		}
		return e.perform(now, in.Control, e.gestures[in.Control].hold, p)
	}
	return e.tap(now, in.Control, p)
}

func (e *Engine) turn(now time.Time, in Input) []Effect {
	if in.Steps < 1 {
		return nil
	}
	if !recent(in.Age) {
		return nope(in.Control)
	}
	p := e.newPress(now, in)
	out := e.perform(now, in.Control, p.tap, p)
	if len(out) == 1 {
		if _, typed := out[0].(SendKeys); typed {
			return slices.Repeat(out, min(in.Steps, maxSteps))
		}
	}
	return out
}

// holds runs the hold action of every control that is down long enough. After a
// late tick it gives those presses up, because they may have been short.
func (e *Engine) holds(now time.Time, late bool) []Effect {
	var out []Effect
	for _, c := range controls {
		p := e.presses[c]
		if p == nil || now.Sub(p.at) < e.opts.HoldAfter {
			continue
		}
		delete(e.presses, c)
		if late {
			out = append(out, nope(c)...)
			continue
		}
		out = append(out, e.perform(now, c, e.gestures[c].hold, p)...)
	}
	return out
}

func (e *Engine) newPress(now time.Time, in Input) *press {
	g := e.gestures[in.Control]
	p := &press{at: now.Add(-in.Age), tag: in.Tag, session: e.target(in.Control), tap: g.tap}
	if g.tapWaiting != nil && e.selected != nil && e.selected.state() == StateScreen {
		p.tap = *g.tapWaiting
	}
	return p
}

// target is the session a control acts on: its own for an agent key, the
// selected one for everything else.
func (e *Engine) target(c Control) *session {
	if key := agentKey(c); key != 0 {
		return e.onKey(key)
	}
	return e.selected
}

func (e *Engine) tap(now time.Time, c Control, p *press) []Effect {
	if agentKey(c) == 0 {
		return e.perform(now, c, p.tap, p)
	}
	s := p.session
	if s == nil || s != e.target(c) {
		return nope(c)
	}
	e.selected = s
	if s.base == StateDone || s.base == StateError {
		s.base = StateIdle
	}
	double := e.gestures[c].double
	if !double.empty() && e.lastTap.session == s && p.at.Sub(e.lastTap.at) <= e.opts.DoubleWithin {
		e.lastTap = agentTap{}
		return e.perform(now, c, double, p)
	}
	e.lastTap = agentTap{session: s, at: p.at}
	return nil
}

// perform carries out an action for a press.
func (e *Engine) perform(now time.Time, c Control, a action, p *press) []Effect {
	switch {
	case a.empty():
		return nil
	case a.name == actKeys:
		if e.guards(a) {
			return nope(c)
		}
		return []Effect{SendKeys{Chord: a.chord}}
	}

	s := p.session
	if s == nil || s != e.target(c) {
		return nope(c)
	}
	switch a.name {
	case actApprove:
		if r := e.pressed(now, p); r != nil && e.seen(p) {
			s.drop(r)
			return []Effect{Answer{Request: r.ref, Decision: wire.Allow}}
		}
	case actDecline:
		if r := e.pressed(now, p); r != nil && e.seen(p) {
			s.drop(r)
			return []Effect{Answer{Request: r.ref, Decision: wire.Deny}}
		}
	case actToScreen:
		if r := e.pressed(now, p); r != nil {
			return s.toScreen(func(other *request) bool { return other == r })
		}
	case actForget:
		return e.remove(s)
	case actFocus:
		if s.local() {
			return []Effect{Focus{Session: s.info()}}
		}
	case actNew:
		// A restored session has no folder until its next event.
		if s.local() && s.cwd != "" {
			return []Effect{NewSession{Session: s.info()}}
		}
	}
	return nope(c)
}

// pressed returns the request that a press was about, or nil. The time on show
// starts again whenever the selection or the showing request changes, so a
// press that began before such a change answers nothing.
func (e *Engine) pressed(now time.Time, p *press) *request {
	r := e.current()
	if r == nil || r != e.onShow.request || p.session != e.selected {
		return nil
	}
	if p.tag != r.tag || !p.at.After(e.onShow.since) || !now.Before(r.deadline) || !e.canHold() {
		return nil
	}
	return r
}

// seen reports whether the request was on show long enough when the control
// went down.
func (e *Engine) seen(p *press) bool {
	since := e.onShow.since
	if e.opts.RequireView {
		since = e.onShow.viewed
	}
	return !since.IsZero() && p.at.Sub(since) >= MinShown
}

// guards reports whether a key combination has to be held back, because it
// could accept a prompt that the user is not looking at. Only sessions on this
// computer count: the pad can't type anywhere else.
func (e *Engine) guards(a action) bool {
	if !e.opts.GuardKeys || !a.answers {
		return false
	}
	selected := e.selected
	selectedWaits := false
	var others []SessionInfo
	for _, s := range e.sessions {
		switch {
		case !s.local() || !s.needsUser():
		case s == selected:
			selectedWaits = true
		default:
			others = append(others, s.info())
		}
	}
	if !selectedWaits {
		return len(others) > 0
	}
	return e.opts.InFront == nil || !e.opts.InFront(selected.info(), others)
}
