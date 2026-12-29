//go:build !windows

package desktop

import (
	"fmt"

	"agentdeck/internal/engine"
)

// Card is the pop-up card, which exists only on Windows.
type Card struct{}

// NewCard always fails on this system.
func NewCard(corner string, _ CardEvents) (*Card, error) {
	if err := checkCorner(corner); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("the pop-up card is %w", ErrNotAvailable)
}

// Set does nothing on this system.
func (*Card) Set(CardContent) {}

// Check does nothing on this system.
func (*Card) Check(CardContent) {}

// Close does nothing on this system.
func (*Card) Close() {}

// Focuser brings the window of a session to the front, which works only on
// Windows.
type Focuser struct{}

// NewFocuser always returns an error on this system. The Focuser it returns
// can be used, and refuses every request.
func NewFocuser(Chord) (*Focuser, error) { return &Focuser{}, errNoFocus() }

// Chord is always empty on this system.
func (*Focuser) Chord() string { return "" }

// Request always fails on this system.
func (*Focuser) Request(engine.SessionInfo) error { return errNoFocus() }

// Close does nothing on this system.
func (*Focuser) Close() {}

func errNoFocus() error {
	return fmt.Errorf("bringing a window to the front is %w", ErrNotAvailable)
}

// InFront is always false on this system, which keeps the guarded keys held
// back.
func InFront(engine.SessionInfo, []engine.SessionInfo) bool { return false }
