package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// controls lists everything on the pad. The agent keys come first, in order.
var controls = []Control{
	"a1", "a2", "a3", "a4", "a5", "a6",
	"c1", "c2", "c3", "c4", "c5", "c6",
	"kp", "kl", "kr", "jp", "ju", "jd", "jl", "jr",
}

// agentKey returns 1 to 6 for an agent key and 0 for any other control.
func agentKey(c Control) int {
	if i := slices.Index(controls, c); i < Keys {
		return i + 1
	}
	return 0
}

func turns(c Control) bool { return c == "kl" || c == "kr" }

const (
	actApprove  = "approve"
	actDecline  = "decline"
	actToScreen = "to_screen"
	actNew      = "new_session"
	actFocus    = "focus_window"
	actForget   = "forget_session"
	actNone     = "none"
	actKeys     = "key"
)

// action is one checked entry of a Gesture. The zero value does nothing.
type action struct {
	name  string
	chord string // for actKeys
	// answers is set when the chord could accept a prompt in the window that
	// has the keyboard.
	answers bool
}

func (a action) empty() bool { return a.name == "" }

type gesture struct {
	tap, hold, double, whileHeld action
	tapWaiting                   *action // nil means the same as tap
}

// compile checks the options and prepares the gestures.
func compile(o Options) (map[Control]gesture, error) {
	if min(o.HoldAfter, o.DoubleWithin, o.HoldCodex, o.HoldClaude, o.HoldClaudeSubagent, o.ForgetAfter) < 0 {
		return nil, errors.New("a time setting is negative")
	}
	gestures := make(map[Control]gesture, len(o.Controls))
	for _, c := range slices.Sorted(maps.Keys(o.Controls)) {
		g, err := compileGesture(c, o.Controls[c])
		if err != nil {
			return nil, fmt.Errorf("control %q: %w", c, err)
		}
		if !g.hold.empty() && o.HoldAfter == 0 {
			return nil, fmt.Errorf("control %q: a hold action needs a hold time", c)
		}
		if !g.double.empty() && o.DoubleWithin == 0 {
			return nil, fmt.Errorf("control %q: a double press action needs a double press time", c)
		}
		gestures[c] = g
	}
	return gestures, nil
}

func compileGesture(c Control, from Gesture) (gesture, error) {
	var g gesture
	if !slices.Contains(controls, c) {
		return g, errors.New("the pad has no such control")
	}
	var waiting action
	for _, entry := range []struct {
		name string
		text string
		to   *action
	}{
		{"tap", from.Tap, &g.tap},
		{"hold", from.Hold, &g.hold},
		{"double", from.Double, &g.double},
		{"while held", from.WhileHeld, &g.whileHeld},
		{"tap while waiting", from.TapWaiting, &waiting},
	} {
		a, err := parseAction(entry.text)
		if err != nil {
			return g, fmt.Errorf("%s: %w", entry.name, err)
		}
		*entry.to = a
	}
	if from.TapWaiting != "" {
		g.tapWaiting = &waiting
	}

	isAgentKey := agentKey(c) != 0
	switch {
	case isAgentKey && (!g.tap.empty() || !waiting.empty() || !g.whileHeld.empty()):
		return g, errors.New("a tap on an agent key always selects, so only hold and double can be set")
	case !isAgentKey && !g.double.empty():
		return g, errors.New("only agent keys have a double press")
	case !g.whileHeld.empty() && g.whileHeld.name != actKeys:
		return g, errors.New("only a key combination can be held down")
	case !g.whileHeld.empty() && (!g.tap.empty() || !g.hold.empty() || !waiting.empty()):
		return g, errors.New("a key that is held down can't also have a tap or hold action")
	case turns(c) && (!g.hold.empty() || !g.whileHeld.empty()):
		return g, errors.New("the knob can't be held while it turns")
	case turns(c) && (g.tap.name == actApprove || waiting.name == actApprove):
		return g, errors.New("turning the knob can't approve, because it can move by accident")
	}
	return g, nil
}

func parseAction(text string) (action, error) {
	if chord, ok := strings.CutPrefix(text, "key:"); ok {
		answers, err := checkChord(chord)
		if err != nil {
			return action{}, err
		}
		return action{name: actKeys, chord: chord, answers: answers}, nil
	}
	switch text {
	case "", actNone:
		return action{}, nil
	case actApprove, actDecline, actToScreen, actNew, actFocus, actForget:
		return action{name: text}, nil
	}
	return action{}, fmt.Errorf("unknown action %q", text)
}

// quietKeys are the named keys that never accept a prompt.
var quietKeys = []string{
	"escape", "backspace", "delete", "insert", "home", "end", "pageup", "pagedown",
	"up", "down", "left", "right", "minus", "equal",
}

// checkChord reports whether a key combination could accept a prompt: Enter,
// or Tab, Space, a letter or a digit, alone or with Shift. Terminals can't tell
// Enter from Ctrl+M or Ctrl+J, and many not from Enter with Ctrl or Alt, so
// those count too. It refuses names it doesn't know, because a misspelled Enter
// would get past the guard.
func checkChord(chord string) (answers bool, err error) {
	parts := strings.Split(strings.ToLower(chord), "+")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	mods, key := parts[:len(parts)-1], parts[len(parts)-1]
	plain, ctrl := true, false
	for _, mod := range mods {
		switch mod {
		case "shift":
		case "ctrl", "alt", "win", "cmd":
			plain, ctrl = false, ctrl || mod == "ctrl"
		default:
			return false, fmt.Errorf("unknown modifier in key combination %q", chord)
		}
	}
	switch {
	case key == "enter", ctrl && (key == "m" || key == "j"):
		return true, nil
	case key == "tab" || key == "space",
		len(key) == 1 && (key >= "a" && key <= "z" || key >= "0" && key <= "9"):
		return plain, nil
	case slices.Contains(quietKeys, key) || functionKey(key):
		return false, nil
	}
	return false, fmt.Errorf("unknown key in key combination %q", chord)
}

func functionKey(key string) bool {
	digits, ok := strings.CutPrefix(key, "f")
	n, err := strconv.Atoi(digits)
	return ok && err == nil && n >= 1 && n <= 24 && digits == strconv.Itoa(n)
}
