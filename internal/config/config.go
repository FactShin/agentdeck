// Package config reads agentdeck.toml and turns it into the settings the other
// parts use. agentdeck.example.toml at the root of the repo lists every
// setting with its default.
package config

import (
	"fmt"
	"maps"
	"time"

	"agentdeck/internal/engine"
)

// FileName is the settings file inside the agentdeck folder.
const FileName = "agentdeck.toml"

// Role says whether the pad is plugged into this computer.
type Role string

const (
	Hub       Role = "hub"
	Satellite Role = "satellite"
)

// Corner is where the pop-up card appears.
type Corner string

const (
	TopLeft     Corner = "top-left"
	TopRight    Corner = "top-right"
	BottomLeft  Corner = "bottom-left"
	BottomRight Corner = "bottom-right"
)

// Color is one light color.
type Color struct{ R, G, B uint8 }

// Hex returns the color the way pad messages spell it, such as "ff8c00".
func (c Color) Hex() string { return fmt.Sprintf("%02x%02x%02x", c.R, c.G, c.B) }

// Config holds every setting. It never holds a value outside its limits when
// it comes from Load or Default.
type Config struct {
	Role        Role
	ForgetAfter time.Duration
	Approvals   Approvals
	Card        Card
	Colors      Colors
	Timing      Timing
	// Controls has an entry for every control on the pad. Key combinations are
	// spelled the way Chord.String spells them, so they can be compared.
	Controls   map[engine.Control]engine.Gesture
	NewSession NewSession
	Network    Network
}

// Approvals says how requests are held and answered.
type Approvals struct {
	CodexWait          time.Duration
	ClaudeWait         time.Duration
	ClaudeSubagentWait time.Duration
	RequireView        bool
	GuardKeys          bool
}

// Card is the pop-up window.
type Card struct {
	Enabled bool
	Corner  Corner
}

// Colors are the light colors by state. Waiting covers both asking and screen.
type Colors struct {
	Idle, Working, Waiting, Done, Error Color
}

// Timing tells a tap from a hold and from a double press.
type Timing struct {
	Hold        time.Duration
	DoublePress time.Duration
}

// CwdPlaceholder is replaced by the session's folder in a NewSession command.
const CwdPlaceholder = "{cwd}"

// NewSession holds one command per tool: the program, then its arguments. They
// still contain CwdPlaceholder.
type NewSession struct {
	Claude []string
	Codex  []string
}

// Network controls the listener for other computers.
type Network struct {
	Enabled bool
	Port    int
}

// Default returns the settings used when the file says nothing.
func Default() Config {
	return Config{
		Role:        Hub,
		ForgetAfter: 3 * time.Hour,
		Approvals: Approvals{
			CodexWait:          30 * time.Second,
			ClaudeWait:         9 * time.Minute,
			ClaudeSubagentWait: 30 * time.Second,
			RequireView:        true,
			GuardKeys:          true,
		},
		Card: Card{Enabled: true, Corner: BottomRight},
		Colors: Colors{
			Idle:    Color{0xff, 0xff, 0xff},
			Working: Color{0x00, 0x50, 0xff},
			Waiting: Color{0xff, 0x8c, 0x00},
			Done:    Color{0x00, 0xc8, 0x3c},
			Error:   Color{0xff, 0x00, 0x00},
		},
		Timing:   Timing{Hold: 600 * time.Millisecond, DoublePress: 350 * time.Millisecond},
		Controls: defaultControls(),
		NewSession: NewSession{
			Claude: []string{"wt.exe", "-d", CwdPlaceholder, "claude"},
			Codex:  []string{"wt.exe", "-d", CwdPlaceholder, "codex"},
		},
		Network: Network{Enabled: false, Port: 47615},
	}
}

func defaultControls() map[engine.Control]engine.Gesture {
	controls := map[engine.Control]engine.Gesture{
		"c1": {Tap: "key:Shift+Up", Hold: "key:Shift+Down"},
		"c2": {Tap: "approve"},
		"c3": {Tap: "decline", Hold: "to_screen"},
		"c4": {Tap: "new_session"},
		"c5": {WhileHeld: "key:F13"},
		"c6": {Tap: "key:Enter"},

		"kl": {Tap: "key:PageUp", TapWaiting: "key:Up"},
		"kr": {Tap: "key:PageDown", TapWaiting: "key:Down"},
		"kp": {Tap: "key:Enter"},

		"ju": {Tap: "key:Shift+Tab"},
		"jd": {Tap: "key:Escape"},
		"jl": {Tap: "key:Ctrl+Home"},
		"jr": {Tap: "key:Ctrl+End"},
		"jp": {},
	}
	for _, key := range agentKeys {
		controls[key] = engine.Gesture{Double: "focus_window", Hold: "forget_session"}
	}
	return controls
}

// Engine returns the part of the settings that the engine needs. The caller
// adds InFront, Alive and SandboxOnly.
func (c Config) Engine() engine.Options {
	return engine.Options{
		Controls:           maps.Clone(c.Controls),
		HoldAfter:          c.Timing.Hold,
		DoubleWithin:       c.Timing.DoublePress,
		HoldCodex:          c.Approvals.CodexWait,
		HoldClaude:         c.Approvals.ClaudeWait,
		HoldClaudeSubagent: c.Approvals.ClaudeSubagentWait,
		RequireView:        c.Approvals.RequireView,
		GuardKeys:          c.Approvals.GuardKeys,
		ForgetAfter:        c.ForgetAfter,
	}
}
