package engine

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"agentdeck/internal/wire"
)

// lateWithin limits how far behind an event may be to count as out of order.
// Beyond that the computer's clock was probably set back.
const lateWithin = 10 * time.Second

type session struct {
	ref    SessionRef
	folder string
	cwd    string
	pid    int
	key    int // 1 to 6, or 0

	// named is true once a start or a prompt told the session's own folder.
	named bool

	// base is the state when nothing below needs the user.
	base     State
	held     []*request      // open on the pad, oldest first
	onScreen []call          // requests the agent asks about itself
	waiting  map[string]bool // subagent ids, or "", that wait for something else on the screen

	lastEvent time.Time
	turnKind  wire.Kind // the last event that began or ended a turn
	turnAt    time.Time // the time its hook gave it
	failedAt  time.Time // when a model call failed that may still be retried
	lastState State
	since     time.Time // when lastState began
}

// call is the tool call that a request is about.
type call struct {
	agent       string
	fingerprint string
	asked       time.Time // the time the request's hook gave it
}

func callOf(ev wire.Event) call {
	return call{agent: ev.Agent, fingerprint: ev.Fingerprint, asked: ev.At}
}

// request is held while its hook's connection is open.
type request struct {
	call
	ref      RequestRef
	tag      string
	body     wire.Request
	deadline time.Time
}

func (s *session) state() State {
	switch {
	case len(s.held) > 0:
		return StateAsking
	case len(s.onScreen) > 0 || len(s.waiting) > 0:
		return StateScreen
	}
	return s.base
}

func (s *session) needsUser() bool {
	st := s.state()
	return st == StateAsking || st == StateScreen
}

func (s *session) local() bool { return s.ref.Machine == "" }

func (s *session) info() SessionInfo {
	return SessionInfo{Ref: s.ref, Folder: s.folder, Cwd: s.cwd, PID: s.pid}
}

// update takes over what every event says about its session.
func (s *session) update(now time.Time, ev wire.Event) {
	s.lastEvent = now
	if ev.PID != 0 {
		s.pid = ev.PID
	}
	// The folder names the session, so it stays the same when the agent moves
	// to a subfolder later. Codex tool events give the folder of the command,
	// so they only count while nothing better is known. While a request is held
	// the name stays, because the user may be reading it next to the command.
	tells := ev.Agent == "" && (ev.Kind == wire.KindStart || ev.Kind == wire.KindPrompt && !s.named)
	if ev.Cwd != "" && len(s.held) == 0 && (tells || s.folder == "") {
		s.cwd, s.folder = ev.Cwd, folderName(ev.Cwd)
		s.named = tells
	}
}

// detail is the text of a request, with the folder in front unless it is
// certainly the one the session is known by. After a restart only the name of
// that is known, and "/" has no name at all.
func (s *session) detail(ev wire.Event) string {
	text := ev.Request.Detail
	known := s.cwd != "" && s.folder != "" && trimPath(ev.Cwd) == trimPath(s.cwd)
	if text == "" || ev.Cwd == "" || known {
		return text
	}
	return "In " + oneLine(ev.Cwd) + ":\n" + text
}

// oneLine writes line breaks as codes. Folder names on Linux and macOS can hold
// them, and could then pass for a part of the command.
func oneLine(path string) string {
	var b strings.Builder
	for _, r := range path {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isLate reports whether an event was made before the last turn change but
// arrived after it. Codex may run hooks out of order.
func (s *session) isLate(at time.Time) bool { return madeBefore(at, s.turnAt) }

// madeBefore compares the times that hooks gave to two events. It is false if
// either is unknown.
func madeBefore(at, other time.Time) bool {
	behind := other.Sub(at)
	return !at.IsZero() && behind > 0 && behind < lateWithin
}

// active records that an agent is doing something. Another agent of the same
// session may still wait for the user.
func (s *session) active(agent string) {
	s.base = StateWorking
	delete(s.waiting, agent)
}

// reset closes everything that is open and sets the state.
func (s *session) reset(base State) []Effect {
	var out []Effect
	for _, r := range s.held {
		out = append(out, Answer{Request: r.ref, Decision: wire.NoDecision})
	}
	s.held, s.onScreen = nil, nil
	clear(s.waiting)
	s.failedAt = time.Time{}
	s.base = base
	return out
}

// turn handles an event that begins or ends a turn.
//
// A background subagent outlives the turn that started it, and Claude Code
// also reports a prompt when one is finished. So what subagents still ask on
// the pad stays open, as long as their hooks keep the connection. What they ask
// on the screen is only cleared at the end of a turn, because no event tells
// when the user refuses there.
func (s *session) turn(kind wire.Kind, base State) []Effect {
	if kind != wire.KindPrompt && kind != wire.KindDone {
		return s.reset(base)
	}
	var out []Effect
	s.held = slices.DeleteFunc(s.held, func(r *request) bool {
		if r.agent != "" {
			return false
		}
		out = append(out, Answer{Request: r.ref, Decision: wire.NoDecision})
		return true
	})
	if kind == wire.KindDone {
		s.onScreen = nil
		clear(s.waiting)
	} else {
		s.onScreen = slices.DeleteFunc(s.onScreen, func(c call) bool { return c.agent == "" })
		delete(s.waiting, "")
	}
	s.failedAt = time.Time{}
	s.base = base
	return out
}

func anyRequest(*request) bool { return true }

// toScreen releases the held requests that match. The agent now asks about
// them itself, so they stay open there.
func (s *session) toScreen(match func(*request) bool) []Effect {
	var out []Effect
	s.held = slices.DeleteFunc(s.held, func(r *request) bool {
		if !match(r) {
			return false
		}
		out = append(out, Answer{Request: r.ref, Decision: wire.NoDecision})
		s.onScreen = append(s.onScreen, r.call)
		return true
	})
	return out
}

// drop forgets a held request. The caller sends the answer, if there is one.
func (s *session) drop(r *request) {
	s.held = slices.DeleteFunc(s.held, func(other *request) bool { return other == r })
}

// folderName returns the last part of a Windows or Unix path. The path may
// come from another computer, so path/filepath can't be used.
func folderName(path string) string {
	path = trimPath(path)
	return path[strings.LastIndexAny(path, `/\`)+1:]
}

func trimPath(path string) string { return strings.TrimRight(path, `/\`) }
