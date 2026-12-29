package engine

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"time"
)

const (
	aliveEvery     = 10 * time.Second // how often processes are checked
	modelRetry     = 8 * time.Second  // a failed model call may be retried this long
	takeoverWithin = 5 * time.Second  // how long an ended session's key waits for its successor
	tagAttempts    = 100

	// maxPerComputer limits the sessions of another computer, so that it can't
	// fill the memory of this one.
	maxPerComputer = 64

	// tickLate is a pause between two ticks that means the program was held
	// up. The release of a control may still be on its way then, so nobody
	// knows how long the control was down.
	tickLate = 250 * time.Millisecond
)

// Engine holds all sessions, requests and presses. It is not safe for use by
// several goroutines at once.
type Engine struct {
	opts     Options
	gestures map[Control]gesture

	pad      PadStatus
	closed   bool
	sessions []*session // in the order they appeared
	ended    []ended
	selected *session // always has a key
	onShow   onShow

	presses  map[Control]*press // waiting for a release or for the hold time
	typing   map[Control]action // keys the pad holds down until a release
	lastTap  agentTap
	usedTags map[string]bool

	ticked       time.Time // the last Tick
	aliveChecked time.Time
}

// New checks the options and returns an engine without a pad or sessions.
func New(o Options) (*Engine, error) {
	gestures, err := compile(o)
	if err != nil {
		return nil, err
	}
	if o.NewTag == nil {
		o.NewTag = randomTag
	}
	return &Engine{
		opts:     o,
		gestures: gestures,
		presses:  map[Control]*press{},
		typing:   map[Control]action{},
		usedTags: map[string]bool{},
	}, nil
}

func randomTag() string {
	b := make([]byte, 3)
	rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// Pad records that the pad came, went or changed. Without a pad that may
// answer, every held request goes to the screen.
func (e *Engine) Pad(now time.Time, status PadStatus) []Effect {
	if e.pad.HasScreen || status.HasScreen {
		// The screen that showed the request may be blank now.
		e.onShow.viewed = time.Time{}
	}
	e.pad = status
	clear(e.presses)
	clear(e.typing)
	e.lastTap = agentTap{}

	var out []Effect
	if !e.canHold() {
		out = e.allToScreen()
	}
	e.settle(now)
	return out
}

// Tick does everything that depends on time passing. Call it every 50 ms.
func (e *Engine) Tick(now time.Time) []Effect {
	if e.closed {
		return nil
	}
	late := e.heldUp(now)
	e.ticked = now
	var out []Effect
	for _, s := range e.sessions {
		out = append(out, s.toScreen(func(r *request) bool { return !now.Before(r.deadline) })...)
		if !s.failedAt.IsZero() && now.Sub(s.failedAt) >= modelRetry {
			out = append(out, s.reset(StateError)...)
		}
	}
	out = append(out, e.dropDead(now)...)
	e.dropQuiet(now)
	out = append(out, e.holds(now, late)...)
	out = append(out, e.letGo()...)
	e.settle(now)
	return out
}

func (e *Engine) heldUp(now time.Time) bool { return now.Sub(e.ticked) > tickLate }

// Close releases every held request. Later requests are refused at once.
func (e *Engine) Close(now time.Time) []Effect {
	e.closed = true
	out := e.allToScreen()
	e.settle(now)
	return out
}

// View returns what the lights, the card and the pad's screen should show.
func (e *Engine) View(time.Time) View {
	var v View
	for _, s := range e.sessions {
		if s != e.selected && s.needsUser() {
			v.Waiting++
		}
	}
	for i := range v.Keys {
		v.Keys[i].State = StateNone
		if s := e.onKey(i + 1); s != nil {
			v.Keys[i] = KeyView{State: s.state(), Tool: s.ref.Tool}
		}
	}
	if s := e.selected; s != nil {
		v.Selected = s.key
		v.Showing = s.showing(e.current())
	}
	return v
}

func (s *session) showing(r *request) *Showing {
	out := &Showing{Session: s.info(), State: s.state()}
	if r != nil {
		out.Tag, out.Request, out.Deadline = r.tag, r.body, r.deadline
		out.Queued = len(s.held) - 1
	}
	return out
}

// Held describes the open request with this tag, or returns nil. It does not
// have to be the one on show.
func (e *Engine) Held(tag string) *Showing {
	for _, s := range e.sessions {
		for _, r := range s.held {
			if r.tag == tag {
				return s.showing(r)
			}
		}
	}
	return nil
}

// HeldTag returns the tag of an open request, or "".
func (e *Engine) HeldTag(ref RequestRef) string {
	if _, r := e.request(ref); r != nil {
		return r.tag
	}
	return ""
}

// CannotShow releases a request that no view can show in full, so that the
// agent asks at once instead of after the whole wait.
func (e *Engine) CannotShow(now time.Time, tag string) []Effect {
	if !e.opts.RequireView {
		return nil
	}
	var out []Effect
	for _, s := range e.sessions {
		out = append(out, s.toScreen(func(r *request) bool { return r.tag == tag })...)
	}
	e.settle(now)
	return out
}

// Forget removes every session of a computer that is no longer paired.
func (e *Engine) Forget(now time.Time, machine string) []Effect {
	var out []Effect
	for _, s := range slices.Clone(e.sessions) {
		if s.ref.Machine == machine {
			out = append(out, e.remove(s)...)
		}
	}
	e.settle(now)
	return out
}

// settle brings keys and the showing request in line after any change.
func (e *Engine) settle(now time.Time) {
	for _, s := range e.sessions {
		if st := s.state(); st != s.lastState {
			s.lastState, s.since = st, now
		}
	}
	e.ended = slices.DeleteFunc(e.ended, func(old ended) bool { return now.Sub(old.at) > takeoverWithin })
	e.assignKeys()
	e.updateOnShow(now)
}

func (e *Engine) allToScreen() []Effect {
	var out []Effect
	for _, s := range e.sessions {
		out = append(out, s.toScreen(anyRequest)...)
	}
	return out
}

// dropDead removes sessions whose process on this computer is gone.
func (e *Engine) dropDead(now time.Time) []Effect {
	if e.opts.Alive == nil || now.Sub(e.aliveChecked) < aliveEvery {
		return nil
	}
	e.aliveChecked = now
	var out []Effect
	for _, s := range slices.Clone(e.sessions) {
		if s.local() && s.pid != 0 && !e.opts.Alive(s.pid) {
			out = append(out, e.remove(s)...)
		}
	}
	return out
}

// dropQuiet removes sessions without events for ForgetAfter. Zero keeps them.
// A long turn can be quiet, so a working session stays while its process runs.
// Without a process to look at, such as for Codex and for other computers, it
// may have ended long ago.
func (e *Engine) dropQuiet(now time.Time) {
	if e.opts.ForgetAfter == 0 {
		return
	}
	for _, s := range slices.Clone(e.sessions) {
		alive := s.local() && s.pid != 0 && e.opts.Alive != nil // dropDead checks it
		busy := s.state() == StateAsking || s.state() == StateWorking && alive
		if !busy && now.Sub(s.lastEvent) >= e.opts.ForgetAfter {
			e.remove(s)
		}
	}
}
