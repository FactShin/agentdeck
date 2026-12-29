package desktop

import (
	"fmt"
	"strings"
)

// Modifiers of a Chord. The values are the ones RegisterHotKey uses.
const (
	ModAlt   = 0x1
	ModCtrl  = 0x2
	ModShift = 0x4
	ModWin   = 0x8
)

const (
	keyF1  = 0x70
	keyF12 = 0x7b
	keyF24 = 0x87
)

// Chord is a key combination: Mod values joined with |, and a Windows virtual
// key code.
type Chord struct {
	Mods uint32
	Key  uint32
}

// FocusChord is the combination the pad types to let the companion bring a
// window forward. No ordinary keyboard has an F24 key.
var FocusChord = Chord{Mods: ModCtrl | ModAlt | ModShift, Key: keyF24}

// String returns the name used in agentdeck.toml, such as Ctrl+Alt+Shift+F24.
func (c Chord) String() string {
	var parts []string
	for _, m := range []struct {
		bit  uint32
		name string
	}{{ModCtrl, "Ctrl"}, {ModAlt, "Alt"}, {ModShift, "Shift"}, {ModWin, "Win"}} {
		if c.Mods&m.bit != 0 {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, c.keyName()), "+")
}

func (c Chord) keyName() string {
	switch {
	case c.Key >= keyF1 && c.Key <= keyF24:
		return fmt.Sprintf("F%d", c.Key-keyF1+1)
	case c.Key >= 'A' && c.Key <= 'Z', c.Key >= '0' && c.Key <= '9':
		return string(rune(c.Key))
	}
	return fmt.Sprintf("key 0x%02X", c.Key)
}

func (c Chord) check() error {
	switch {
	case c.Key == keyF12:
		return fmt.Errorf("%s can't be used, because Windows keeps F12 for debuggers", c)
	case strings.HasPrefix(c.keyName(), "key "):
		return fmt.Errorf("%s can't be used, pick a letter, a digit or F1 to F24", c)
	case c.Mods == 0 || c.Mods&^(ModAlt|ModCtrl|ModShift|ModWin) != 0:
		return fmt.Errorf("%s can't be used, it needs Ctrl, Alt, Shift or Win", c)
	}
	return nil
}
