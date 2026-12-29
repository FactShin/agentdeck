// Package engine decides everything: which session has which key, what each
// light shows, and whether a press may answer a request.
//
// It does no input or output and starts no goroutines. The caller passes the
// time in, calls one method at a time, and carries out the returned effects in
// order. docs/design.md holds the rules this package has to keep.
package engine

import (
	"time"

	"agentdeck/internal/wire"
)

// Keys is the number of agent keys on the pad.
const Keys = 6

// Limits on answering a request. They are not in the config file on purpose.
const (
	MinShown    = 400 * time.Millisecond // a request must be on show this long first
	MaxPressAge = 500 * time.Millisecond // an older press answers nothing
)

// State is what a key shows. Its value is the letter used in pad messages.
type State byte

const (
	StateNone    State = '-'
	StateIdle    State = 'i'
	StateWorking State = 'w'
	StateAsking  State = 'a' // the pad can answer
	StateScreen  State = 's' // the user has to answer at the computer
	StateDone    State = 'd'
	StateError   State = 'e'
)

// Peer is the computer a message came from, as proven by its connection. It is
// never taken from the message itself.
type Peer struct {
	Name       string // empty for the hub itself
	MayApprove bool   // the hub itself is always true
}

// SessionRef identifies one session.
type SessionRef struct {
	Machine string // Peer.Name
	Tool    wire.Tool
	ID      string
}

// RequestRef identifies one request. The machine is part of it so that one
// computer can never touch a request from another.
type RequestRef struct {
	Machine string
	ID      string
}

// SessionInfo is what the desktop side needs to act on a session.
type SessionInfo struct {
	Ref    SessionRef
	Folder string // last part of Cwd, safe to log
	Cwd    string // never log
	PID    int
}

// PadStatus describes the connected pad. The zero value means no pad.
type PadStatus struct {
	Connected bool
	Simulated bool // requests are never held for a simulated pad, unless Options.SandboxOnly
	HasScreen bool
	// NoView means nothing can show the user what a request is about. While
	// Options.RequireView is on, no request is held then.
	NoView bool
}

// Control names a physical control, using the names in pad messages.
type Control string

// InputKind is what happened to a control.
type InputKind string

const (
	Down InputKind = "down"
	Up   InputKind = "up"
	Turn InputKind = "turn"
)

// Input is one physical event from the pad.
type Input struct {
	Control Control
	Kind    InputKind
	Steps   int           // for Turn, always positive
	Tag     string        // the request tag the pad was showing at that moment
	Age     time.Duration // how long ago it happened
}

// Effect is something the caller must carry out.
type Effect interface{ effect() }

// Answer goes to the one hook connection that asked. NoDecision releases the
// hook so the agent shows its own prompt.
type Answer struct {
	Request  RequestRef
	Decision wire.Decision
}

// SendKeys makes the pad type a key combination such as "Shift+Up". With
// Hold set the pad keeps it down until Control is physically released.
type SendKeys struct {
	Chord   string
	Hold    bool
	Control Control
}

// ReleaseKeys makes the pad let go of what it holds down for Control.
type ReleaseKeys struct{ Control Control }

// Focus brings the session's window to the front.
type Focus struct{ Session SessionInfo }

// NewSession opens a terminal running the same tool in the same folder.
type NewSession struct{ Session SessionInfo }

// Nope tells the user a press did nothing. Key is 1 to 6, or 0 for the pad.
type Nope struct{ Key int }

func (Answer) effect()      {}
func (SendKeys) effect()    {}
func (ReleaseKeys) effect() {}
func (Focus) effect()       {}
func (NewSession) effect()  {}
func (Nope) effect()        {}

// KeyView is one agent key.
type KeyView struct {
	State State
	Tool  wire.Tool // empty when State is StateNone
}

// Showing describes the selected session for the pop-up card and the screen.
type Showing struct {
	Session SessionInfo
	State   State
	// The rest is set only while a held request is showing.
	Tag      string // changes with every request, and is never reused
	Request  wire.Request
	Deadline time.Time // when the request goes to the screen by itself
	Queued   int       // further requests open on this session
}

// View is everything the outputs need. Equal views need no redraw.
type View struct {
	Keys     [Keys]KeyView
	Selected int      // 1 to 6, or 0
	Showing  *Showing // nil when nothing is selected
	// Waiting counts other sessions that need the user, with or without a key.
	Waiting int
}

// Saved is what may be written to disk about a session.
type Saved struct {
	Ref    SessionRef `json:"ref"`
	Folder string     `json:"folder"`
	Key    int        `json:"key"`
	State  State      `json:"state"`
	PID    int        `json:"pid"`
}

// Gesture is what a control does. Actions are "approve", "decline",
// "to_screen", "new_session", "focus_window", "forget_session", "none", or
// "key:" and a key combination.
type Gesture struct {
	Tap       string
	Hold      string
	Double    string // agent keys only
	WhileHeld string // excludes Tap and Hold
	// TapWaiting replaces Tap while the selected session is StateScreen.
	TapWaiting string
}

// Options configure the engine.
type Options struct {
	Controls map[Control]Gesture

	HoldAfter    time.Duration // press this long for the hold action
	DoubleWithin time.Duration

	HoldCodex          time.Duration // how long to hold each kind of request
	HoldClaude         time.Duration
	HoldClaudeSubagent time.Duration

	// RequireView refuses to approve until Shown was called for the request.
	RequireView bool
	// GuardKeys holds back keys that could approve a prompt by accident.
	GuardKeys bool
	// ForgetAfter drops quiet sessions. One that is working stays if Alive can
	// tell that its process still runs.
	ForgetAfter time.Duration

	// SandboxOnly is set by the simulator, which runs apart from real hooks.
	// Only then may a simulated pad answer requests.
	SandboxOnly bool

	// InFront reports whether the session's window is the one the user is
	// typing in and none of the others share it. Nil means never.
	InFront func(session SessionInfo, others []SessionInfo) bool
	// Alive reports whether a process on this computer still runs. Nil means
	// always.
	Alive func(pid int) bool
	// NewTag returns a short random tag. Nil uses crypto/rand.
	NewTag func() string
}

// The methods of Engine, implemented in this package:
//
//	New(o Options) (*Engine, error)       refuses unknown actions and controls
//	Event(now, Peer, wire.Event) []Effect a KindAsk is held, or answered at once with NoDecision
//	Gone(now, RequestRef) []Effect        the hook's connection closed
//	PeerLost(now, machine string) []Effect the link to a computer dropped
//	Pad(now, PadStatus) []Effect          the pad came, went or changed
//	Shown(now, tag string)                the card or the pad's screen shows this request
//	Hidden(now)                           nothing shows a request any more
//	Held(tag) *Showing                    an open request, on show or not
//	HeldTag(RequestRef) string            its tag
//	CannotShow(now, tag string) []Effect  no view can show this request in full
//	Forget(now, machine string) []Effect  that computer is no longer paired
//	Input(now, Input) []Effect            a physical event
//	Tick(now) []Effect                    call every 50 ms
//	View(now) View
//	Save() []Saved
//	Restore(now, []Saved)                 working sessions come back idle, waiting ones at the screen
//	Close(now) []Effect                   releases every held request
