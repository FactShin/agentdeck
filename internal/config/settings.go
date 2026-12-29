package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"agentdeck/internal/engine"
)

// setter checks one value from the file and stores it.
type setter func(c *Config, value any) error

// settings lists everything the file may contain.
var settings = settingTable()

var agentKeys = []engine.Control{"a1", "a2", "a3", "a4", "a5", "a6"}

// The hooks give up after 110 and 590 seconds, see internal/install. A little
// of that is needed to let go in time.
const (
	longestCodexWait  = 100 * time.Second
	longestClaudeWait = 9*time.Minute + 30*time.Second
)

const (
	shortestWait       = 5 * time.Second
	longestWait        = 5 * time.Minute
	commandKeys        = 6
	lowestPort         = 1024
	highestPort        = 65535
	shortestForget     = time.Minute
	longestForget      = 7 * 24 * time.Hour
	shortestHold       = 200 * time.Millisecond
	longestHold        = 3 * time.Second
	shortestDoubleTime = 100 * time.Millisecond
	longestDoubleTime  = time.Second
)

func settingTable() map[string]setter {
	table := map[string]setter{
		"role": choice(func(c *Config) *Role { return &c.Role }, Hub, Satellite),
		"forget_after": duration(func(c *Config) *time.Duration { return &c.ForgetAfter },
			shortestForget, longestForget),

		"approvals.codex_wait": duration(func(c *Config) *time.Duration { return &c.Approvals.CodexWait },
			shortestWait, longestCodexWait),
		"approvals.claude_wait": duration(func(c *Config) *time.Duration { return &c.Approvals.ClaudeWait },
			shortestWait, longestClaudeWait),
		"approvals.claude_subagent_wait": duration(func(c *Config) *time.Duration { return &c.Approvals.ClaudeSubagentWait },
			shortestWait, longestWait),
		"approvals.require_view": boolean(func(c *Config) *bool { return &c.Approvals.RequireView }),
		"approvals.guard_keys":   boolean(func(c *Config) *bool { return &c.Approvals.GuardKeys }),

		"card.enabled": boolean(func(c *Config) *bool { return &c.Card.Enabled }),
		"card.corner": choice(func(c *Config) *Corner { return &c.Card.Corner },
			TopLeft, TopRight, BottomLeft, BottomRight),

		"colors.idle":    color(func(c *Config) *Color { return &c.Colors.Idle }),
		"colors.working": color(func(c *Config) *Color { return &c.Colors.Working }),
		"colors.waiting": color(func(c *Config) *Color { return &c.Colors.Waiting }),
		"colors.done":    color(func(c *Config) *Color { return &c.Colors.Done }),
		"colors.error":   color(func(c *Config) *Color { return &c.Colors.Error }),

		"timing.hold": duration(func(c *Config) *time.Duration { return &c.Timing.Hold },
			shortestHold, longestHold),
		"timing.double_press": duration(func(c *Config) *time.Duration { return &c.Timing.DoublePress },
			shortestDoubleTime, longestDoubleTime),

		"controls.agent_keys.double": gesture(double, press, agentKeys...),
		"controls.agent_keys.hold":   gesture(hold, press, agentKeys...),

		"controls.knob.left":          gesture(tap, turn, "kl"),
		"controls.knob.right":         gesture(tap, turn, "kr"),
		"controls.knob.left_waiting":  gesture(tapWaiting, turn, "kl"),
		"controls.knob.right_waiting": gesture(tapWaiting, turn, "kr"),
		"controls.knob.press":         gesture(tap, press, "kp"),

		"controls.stick.up":    gesture(tap, press, "ju"),
		"controls.stick.down":  gesture(tap, press, "jd"),
		"controls.stick.left":  gesture(tap, press, "jl"),
		"controls.stick.right": gesture(tap, press, "jr"),
		"controls.stick.press": gesture(tap, press, "jp"),

		"new_session.claude": command(func(c *Config) *[]string { return &c.NewSession.Claude }),
		"new_session.codex":  command(func(c *Config) *[]string { return &c.NewSession.Codex }),

		"network.enabled": boolean(func(c *Config) *bool { return &c.Network.Enabled }),
		"network.port":    port,
	}
	for n := 1; n <= commandKeys; n++ {
		section, control := commandKey(n)
		table[section+".tap"] = gesture(tap, press, control)
		table[section+".hold"] = gesture(hold, press, control)
		table[section+".while_held"] = gesture(whileHeld, held, control)
	}
	return table
}

func commandKey(n int) (section string, control engine.Control) {
	return "controls.command_" + strconv.Itoa(n), engine.Control("c" + strconv.Itoa(n))
}

func choice[T ~string](field func(*Config) *T, allowed ...T) setter {
	return func(c *Config, value any) error {
		s, ok := value.(string)
		if !ok || !slices.Contains(allowed, T(s)) {
			quoted := make([]string, len(allowed))
			for i, a := range allowed {
				quoted[i] = strconv.Quote(string(a))
			}
			return fmt.Errorf("%s is not one of the choices. Use %s", show(value), orList(quoted))
		}
		*field(c) = T(s)
		return nil
	}
}

func boolean(field func(*Config) *bool) setter {
	return func(c *Config, value any) error {
		b, ok := value.(bool)
		if !ok {
			return fmt.Errorf("%s is not true or false. Write true or false without quotes", show(value))
		}
		*field(c) = b
		return nil
	}
}

func duration(field func(*Config) *time.Duration, shortest, longest time.Duration) setter {
	return func(c *Config, value any) error {
		s, _ := value.(string)
		d, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf(`%s is not a length of time. Write a number and a unit in quotes, such as "30s", "9m" or "3h"`, show(value))
		}
		if d < shortest || d > longest {
			return fmt.Errorf("%q is out of range. Use %s to %s", s, plainDuration(shortest), plainDuration(longest))
		}
		*field(c) = d
		return nil
	}
}

// plainDuration writes 5m instead of 5m0s.
func plainDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func color(field func(*Config) *Color) setter {
	return func(c *Config, value any) error {
		s, _ := value.(string)
		digits, ok := strings.CutPrefix(s, "#")
		n, err := strconv.ParseUint(digits, 16, 32)
		if !ok || err != nil || len(digits) != 6 {
			return fmt.Errorf(`%s is not a color. Write # and six digits from 0 to f, such as "#ff8c00"`, show(value))
		}
		*field(c) = Color{uint8(n >> 16), uint8(n >> 8), uint8(n)}
		return nil
	}
}

func port(c *Config, value any) error {
	n, ok := value.(int64)
	if !ok || n < lowestPort || n > highestPort {
		return fmt.Errorf("%s is not a usable port. Write a number from %d to %d without quotes", show(value), lowestPort, highestPort)
	}
	c.Network.Port = int(n)
	return nil
}

func command(field func(*Config) *[]string) setter {
	return func(c *Config, value any) error {
		list, ok := value.([]any)
		if !ok || len(list) == 0 {
			return fmt.Errorf(`%s is not a command. Write the program and its arguments as a list, such as ["wt.exe", "-d", "{cwd}", "claude"]`, show(value))
		}
		parts := make([]string, len(list))
		for i, v := range list {
			if parts[i], ok = v.(string); !ok {
				return fmt.Errorf("%s has to be in quotes", show(v))
			}
			// "C:\tools" is valid TOML, but \t in it is a tab.
			if strings.ContainsFunc(parts[i], unicode.IsControl) {
				return fmt.Errorf("%q has a tab or another control character in it. %s", parts[i], backslashHelp)
			}
		}
		if strings.TrimSpace(parts[0]) == "" {
			return errors.New("the program is missing. It is the first entry of the list")
		}
		if strings.Contains(parts[0], CwdPlaceholder) {
			return errors.New("the program can't come from the session's folder. Use {cwd} only after the first entry")
		}
		*field(c) = parts
		return nil
	}
}

// Fields of a gesture.
func tap(g *engine.Gesture) *string        { return &g.Tap }
func hold(g *engine.Gesture) *string       { return &g.Hold }
func double(g *engine.Gesture) *string     { return &g.Double }
func whileHeld(g *engine.Gesture) *string  { return &g.WhileHeld }
func tapWaiting(g *engine.Gesture) *string { return &g.TapWaiting }

// movement is how a control is operated. It limits what it may do.
type movement int

const (
	press movement = iota
	turn           // the knob, which can move by accident
	held           // for as long as the control is down
)

const none = "none"

var actions = []string{"approve", "decline", "to_screen", "new_session", "focus_window", "forget_session", none}

func gesture(field func(*engine.Gesture) *string, how movement, controls ...engine.Control) setter {
	return func(c *Config, value any) error {
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s is not an action. Write the action in quotes", show(value))
		}
		action, err := parseAction(s, how)
		if err != nil {
			return err
		}
		for _, control := range controls {
			g := c.Controls[control]
			at := field(&g)
			*at = action
			// An empty TapWaiting means "the same as Tap", so there "none" has
			// to stay. Everywhere else both mean nothing happens.
			if action == none && at != &g.TapWaiting {
				*at = ""
			}
			c.Controls[control] = g
		}
		return nil
	}
}

func parseAction(s string, how movement) (string, error) {
	if name, ok := strings.CutPrefix(s, "key:"); ok {
		chord, err := ParseChord(name)
		if err != nil {
			return "", fmt.Errorf("%q does not work: %w", s, err)
		}
		return "key:" + chord.String(), nil
	}
	switch {
	case !slices.Contains(actions, s):
		return "", fmt.Errorf(`%q is not an action. Use "key:" and a key combination, or %s`, s, orList(actions))
	case how == held && s != none:
		return "", fmt.Errorf(`%q can't be held down. Use "key:" and a key combination, or none`, s)
	case how == turn && s == "approve":
		return "", errors.New("turning the knob can't approve, because it can move by accident. Use a key that is pressed")
	}
	return s, nil
}

// settleHeldKeys makes each command key either a held key or a pressed one. A
// file that sets one kind replaces a default of the other kind. It returns the
// names of the settings where the file asks for both.
func settleHeldKeys(c *Config, set map[string]bool) (conflicts []string) {
	for n := 1; n <= commandKeys; n++ {
		section, control := commandKey(n)
		g := c.Controls[control]
		if g.WhileHeld == "" || g.Tap == "" && g.Hold == "" {
			continue
		}
		wantsHeld := set[section+".while_held"]
		wantsPress := set[section+".tap"] && g.Tap != "" || set[section+".hold"] && g.Hold != ""
		switch {
		case wantsHeld && wantsPress:
			conflicts = append(conflicts, section+".while_held")
		case wantsHeld:
			g.Tap, g.Hold = "", ""
		default:
			g.WhileHeld = ""
		}
		c.Controls[control] = g
	}
	return conflicts
}

func show(value any) string {
	switch v := value.(type) {
	case string:
		return strconv.Quote(v)
	case map[string]any, []map[string]any:
		return "a section"
	case []any:
		if len(v) == 0 {
			return "an empty list"
		}
		return "a list"
	default:
		return fmt.Sprint(v)
	}
}

func orList(words []string) string {
	last := len(words) - 1
	return strings.Join(words[:last], ", ") + " or " + words[last]
}
