package engine

import (
	"time"

	"agentdeck/internal/wire"
)

// answerMargin is how long before the hook gives up the request is released.
const answerMargin = 2 * time.Second

// onShow is the request that the pad and the card should be showing: the
// oldest one of the selected session.
type onShow struct {
	session *session
	request *request
	since   time.Time
	viewed  time.Time // when Shown confirmed it, or zero
}

// ask holds a permission request, or refuses it so that the agent shows its
// own prompt.
func (e *Engine) ask(now time.Time, from Peer, s *session, ev wire.Event) []Effect {
	s.active(ev.Agent)
	if ev.Agent == "" {
		s.failedAt = time.Time{}
	}
	hasKey := e.claimKey(s)
	hold := e.holdFor(ev)
	if hasKey && hold > 0 && e.canHold() && from.MayApprove && ev.Request.Answerable {
		if tag := e.newTag(); tag != "" {
			body := *ev.Request
			body.Detail = s.detail(ev)
			s.held = append(s.held, &request{
				call:     callOf(ev),
				ref:      RequestRef{from.Name, ev.Request.ID},
				tag:      tag,
				body:     body,
				deadline: now.Add(hold),
			})
			return nil
		}
	}
	s.onScreen = append(s.onScreen, callOf(ev))
	return refuse(from, ev)
}

// canHold reports whether requests may be held at all: a pad that may answer
// is there, and the user can see what it would answer.
func (e *Engine) canHold() bool {
	if e.closed || !e.pad.Connected || e.opts.RequireView && e.pad.NoView {
		return false
	}
	return !e.pad.Simulated || e.opts.SandboxOnly
}

// holdFor returns how long to hold a request. Zero means not at all.
func (e *Engine) holdFor(ev wire.Event) time.Duration {
	hold := e.opts.HoldClaude
	switch {
	case ev.Tool == wire.Codex:
		hold = e.opts.HoldCodex
	case ev.Agent != "":
		hold = e.opts.HoldClaudeSubagent
	}
	// WaitMS comes from outside. Compare it before converting, because a very
	// large number would overflow.
	wait := ev.Request.WaitMS
	if wait <= answerMargin.Milliseconds() {
		return 0
	}
	if wait < (hold + answerMargin).Milliseconds() {
		hold = time.Duration(wait)*time.Millisecond - answerMargin
	}
	return hold
}

// newTag returns a tag that was never used before, or "" if there is none.
func (e *Engine) newTag() string {
	for range tagAttempts {
		if tag := e.opts.NewTag(); tag != "" && !e.usedTags[tag] {
			e.usedTags[tag] = true
			return tag
		}
	}
	return ""
}

func (e *Engine) request(ref RequestRef) (*session, *request) {
	for _, s := range e.sessions {
		for _, r := range s.held {
			if r.ref == ref {
				return s, r
			}
		}
	}
	return nil, nil
}

// current returns the oldest open request of the selected session, or nil.
func (e *Engine) current() *request {
	if e.selected == nil || len(e.selected.held) == 0 {
		return nil
	}
	return e.selected.held[0]
}

// updateOnShow notices when the selection or the showing request changed.
func (e *Engine) updateOnShow(now time.Time) {
	r := e.current()
	if e.onShow.session == e.selected && e.onShow.request == r {
		return
	}
	e.onShow = onShow{session: e.selected, request: r, since: now}
}

// Gone forgets a request whose hook closed its connection. Either it was
// refused on the screen or the hook died and the prompt is still there, so the
// key points at the screen until that agent does something else.
func (e *Engine) Gone(now time.Time, ref RequestRef) []Effect {
	if s, r := e.request(ref); r != nil {
		s.drop(r)
		s.waiting[r.agent] = true
	}
	e.settle(now)
	return nil
}

// PeerLost releases every request from a computer whose link dropped.
func (e *Engine) PeerLost(now time.Time, machine string) []Effect {
	out := e.releaseFrom(machine)
	e.settle(now)
	return out
}

func (e *Engine) releaseFrom(machine string) []Effect {
	var out []Effect
	for _, s := range e.sessions {
		if s.ref.Machine == machine {
			out = append(out, s.toScreen(anyRequest)...)
		}
	}
	return out
}

// Shown records that the user can now see the request with this tag.
func (e *Engine) Shown(now time.Time, tag string) {
	if r := e.onShow.request; r != nil && r.tag == tag && e.onShow.viewed.IsZero() {
		e.onShow.viewed = now
	}
}

// Hidden records that nothing shows a request any more.
func (e *Engine) Hidden(time.Time) {
	e.onShow.viewed = time.Time{}
}
