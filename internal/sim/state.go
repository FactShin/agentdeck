package sim

import (
	"fmt"
	"maps"
	"strings"
	"time"
	"unicode"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

var defaultLabels = map[engine.Control]string{
	"c1": "Effort", "c2": "Approve", "c3": "Decline", "c4": "New", "c5": "Talk", "c6": "Enter",
}

// setupState is sent once to each open page.
type setupState struct {
	Labels map[engine.Control]string `json:"labels"`
	Script bool                      `json:"script"`
}

// pageState is everything on the page that can change.
type pageState struct {
	Connected bool             `json:"connected"`
	Lights    []lightState     `json:"lights"`
	Pressed   []engine.Control `json:"pressed"`
	Holding   []string         `json:"holding"`
	Typed     []Typed          `json:"typed"`
	Nopes     int              `json:"nopes"`
	NopeKey   int              `json:"nopeKey"`
	Screen    []string         `json:"screen"` // null without a screen
	Waiting   int              `json:"waiting"`
	Card      *cardState       `json:"card"`
}

type lightState struct {
	Color    string `json:"color"`
	Text     string `json:"text"`
	Blink    bool   `json:"blink"`
	Codex    bool   `json:"codex"`
	Selected bool   `json:"selected"`
}

type cardState struct {
	Tool     string        `json:"tool"`
	Computer string        `json:"computer"`
	Folder   string        `json:"folder"`
	Text     string        `json:"text"`
	Color    string        `json:"color"`
	Request  *requestState `json:"request"`
}

type requestState struct {
	Tag     string `json:"tag"`
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	Detail  string `json:"detail"`
	Left    string `json:"left"`
	Queued  int    `json:"queued"`
}

func (h *handler) setup() setupState {
	labels := maps.Clone(defaultLabels)
	for control, label := range h.page.Labels {
		if _, ok := labels[control]; ok {
			labels[control] = label
		}
	}
	return setupState{Labels: labels, Script: h.page.Script != nil}
}

func (h *handler) state(now time.Time) pageState {
	pad := h.pad.Snapshot()
	s := pageState{
		Connected: pad.Connected,
		Pressed:   pad.Pressed,
		Holding:   pad.Holding,
		Typed:     pad.Typed,
		Nopes:     pad.Nopes,
		NopeKey:   pad.NopeKey,
		Screen:    pad.Screen,
	}
	color := ""
	for _, light := range pad.Lights {
		s.Lights = append(s.Lights, lightState{
			Color:    light.Color,
			Text:     stateText(light.State),
			Blink:    light.State == engine.StateScreen,
			Codex:    light.Codex,
			Selected: light.Selected,
		})
		if light.Selected {
			color = light.Color
		}
	}
	if h.page.View == nil {
		return s
	}
	view := h.page.View()
	s.Waiting = view.Waiting
	if view.Showing != nil {
		s.Card = card(view.Showing, now)
		s.Card.Color = color
	}
	return s
}

func card(s *engine.Showing, now time.Time) *cardState {
	c := &cardState{
		Tool:     "Claude Code",
		Computer: visible(s.Session.Ref.Machine),
		Folder:   visible(s.Session.Folder),
		Text:     stateText(s.State),
	}
	if s.Session.Ref.Tool == wire.Codex {
		c.Tool = "Codex"
	}
	if c.Computer == "" {
		c.Computer = "this computer"
	}
	if s.State == engine.StateScreen {
		c.Text = "answer at the computer"
	}
	if s.Tag != "" {
		c.Request = &requestState{
			Tag:     s.Tag,
			Tool:    visible(s.Request.ToolName),
			Summary: visible(s.Request.Summary),
			Detail:  visible(s.Request.Detail),
			Left:    timeLeft(s.Deadline.Sub(now)),
			Queued:  s.Queued,
		}
	}
	return c
}

func stateText(s engine.State) string {
	switch s {
	case engine.StateIdle:
		return "ready"
	case engine.StateWorking:
		return "working"
	case engine.StateAsking:
		return "asking"
	case engine.StateScreen:
		return "screen"
	case engine.StateDone:
		return "finished"
	case engine.StateError:
		return "failed"
	}
	return "empty"
}

func timeLeft(left time.Duration) string {
	left = max(left, 0).Truncate(time.Second)
	return fmt.Sprintf("%d:%02d", left/time.Minute, left%time.Minute/time.Second)
}

// visible writes out characters that would otherwise change how a command looks
// without being seen, such as marks that reverse the reading direction.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r > 0xffff:
			fmt.Fprintf(&b, `\U%08x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
