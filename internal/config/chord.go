package config

import (
	"errors"
	"fmt"
	"strings"
)

// Chord is a key combination as a USB keyboard sends it.
type Chord struct {
	Mods byte // one bit per modifier: left Ctrl, Shift, Alt, Win, then the right ones
	Key  byte // usage code on the USB Keyboard/Keypad page
}

const firstModifier = 0xE0 // usage code of left Ctrl; the other seven follow

type namedMod struct {
	name string
	bit  byte
}

// modifiers are in the order Chord.String writes them.
var modifiers = []namedMod{
	{"Ctrl", 1 << 0}, {"Shift", 1 << 1}, {"Alt", 1 << 2}, {"Win", 1 << 3}, {"Cmd", 1 << 3},
}

type namedKey struct {
	name string
	code byte
}

var keys = keyTable()

func keyTable() []namedKey {
	table := []namedKey{
		{"0", 0x27}, {"Enter", 0x28}, {"Escape", 0x29}, {"Backspace", 0x2A},
		{"Tab", 0x2B}, {"Space", 0x2C}, {"Minus", 0x2D}, {"Equal", 0x2E},
		{"Insert", 0x49}, {"Home", 0x4A}, {"PageUp", 0x4B}, {"Delete", 0x4C},
		{"End", 0x4D}, {"PageDown", 0x4E}, {"Right", 0x4F}, {"Left", 0x50},
		{"Down", 0x51}, {"Up", 0x52},
	}
	for i := range byte(26) {
		table = append(table, namedKey{string(rune('A' + i)), 0x04 + i})
	}
	for i := range byte(9) {
		table = append(table, namedKey{string(rune('1' + i)), 0x1E + i})
	}
	for i := range byte(12) {
		table = append(table,
			namedKey{fmt.Sprintf("F%d", i+1), 0x3A + i},
			namedKey{fmt.Sprintf("F%d", i+13), 0x68 + i})
	}
	return table
}

const keyHelp = "Use A to Z, 0 to 9, F1 to F24, Enter, Escape, Tab, Space, Backspace, " +
	"Delete, Insert, Home, End, PageUp, PageDown, Up, Down, Left, Right, Minus or Equal, " +
	"after Ctrl, Shift, Alt or Win"

// ParseChord reads a key combination such as "Ctrl+Shift+K". Upper and lower
// case are the same.
func ParseChord(s string) (Chord, error) {
	var c Chord
	parts := strings.Split(s, "+")
	for _, part := range parts[:len(parts)-1] {
		bit := modifierBit(strings.TrimSpace(part))
		if bit == 0 {
			return Chord{}, fmt.Errorf("%q can't be held together with another key. Use Ctrl, Shift, Alt or Win before the last +", part)
		}
		if c.Mods&bit != 0 {
			return Chord{}, fmt.Errorf("%q is in there twice", part)
		}
		c.Mods |= bit
	}

	last := strings.TrimSpace(parts[len(parts)-1])
	if last == "" {
		return Chord{}, errors.New("the key is missing. " + keyHelp)
	}
	if modifierBit(last) != 0 {
		return Chord{}, fmt.Errorf("%q needs another key after it, such as %q", last, last+"+K")
	}
	for _, k := range keys {
		if strings.EqualFold(k.name, last) {
			c.Key = k.code
			return c, nil
		}
	}
	return Chord{}, fmt.Errorf("%q is not a key name. %s", last, keyHelp)
}

func modifierBit(name string) byte {
	for _, m := range modifiers {
		if strings.EqualFold(m.name, name) {
			return m.bit
		}
	}
	return 0
}

// String returns the one spelling used for this combination everywhere in the
// program: Ctrl, Shift, Alt, Win, then the key.
func (c Chord) String() string {
	var b strings.Builder
	left := c.Mods
	for _, m := range modifiers {
		if left&m.bit != 0 {
			b.WriteString(m.name + "+")
			left &^= m.bit
		}
	}
	for _, k := range keys {
		if k.code == c.Key {
			b.WriteString(k.name)
		}
	}
	return b.String()
}

// Codes returns the usage codes to press together: modifiers first, then the key.
func (c Chord) Codes() []byte {
	var codes []byte
	for bit := range byte(8) {
		if c.Mods&(1<<bit) != 0 {
			codes = append(codes, firstModifier+bit)
		}
	}
	if c.Key != 0 {
		codes = append(codes, c.Key)
	}
	return codes
}
