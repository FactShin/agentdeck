package config

import (
	"bytes"
	"testing"
)

func TestParseChord(t *testing.T) {
	cases := []struct {
		in, spelled string
		codes       []byte
	}{
		{"Shift+Up", "Shift+Up", []byte{225, 82}}, // the example in docs/design.md
		{"F13", "F13", []byte{104}},
		{"A", "A", []byte{0x04}},
		{"z", "Z", []byte{0x1D}},
		{"1", "1", []byte{0x1E}},
		{"9", "9", []byte{0x26}},
		{"0", "0", []byte{0x27}},
		{"F1", "F1", []byte{0x3A}},
		{"F12", "F12", []byte{0x45}},
		{"F24", "F24", []byte{0x73}},
		{"enter", "Enter", []byte{0x28}},
		{"Escape", "Escape", []byte{0x29}},
		{"Backspace", "Backspace", []byte{0x2A}},
		{"Tab", "Tab", []byte{0x2B}},
		{"Space", "Space", []byte{0x2C}},
		{"Minus", "Minus", []byte{0x2D}},
		{"Equal", "Equal", []byte{0x2E}},
		{"Insert", "Insert", []byte{0x49}},
		{"Home", "Home", []byte{0x4A}},
		{"PageUp", "PageUp", []byte{0x4B}},
		{"Delete", "Delete", []byte{0x4C}},
		{"End", "End", []byte{0x4D}},
		{"PageDown", "PageDown", []byte{0x4E}},
		{"Right", "Right", []byte{0x4F}},
		{"Left", "Left", []byte{0x50}},
		{"Down", "Down", []byte{0x51}},
		{"cmd + k", "Win+K", []byte{0xE3, 0x0E}},
		{"win+alt+shift+ctrl+K", "Ctrl+Shift+Alt+Win+K", []byte{0xE0, 0xE1, 0xE2, 0xE3, 0x0E}},
	}
	for _, c := range cases {
		chord, err := ParseChord(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got := chord.Codes(); !bytes.Equal(got, c.codes) {
			t.Errorf("%q: codes %v, want %v", c.in, got, c.codes)
		}
		if got := chord.String(); got != c.spelled {
			t.Errorf("%q: spelled %q, want %q", c.in, got, c.spelled)
		}
		if again, err := ParseChord(chord.String()); err != nil || again != chord {
			t.Errorf("%q: %q reads back as %v, %v", c.in, chord, again, err)
		}
	}
}

func TestParseChordRefuses(t *testing.T) {
	for _, in := range []string{"", "+", "Ctrl", "Ctrl+", "Ctrl+Shift", "K+Ctrl", "A+B", "Ctrl+Ctrl+K", "Win+Cmd+K", "F0", "F25", "F01", "Esc", "é", "Ctrl K"} {
		if c, err := ParseChord(in); err == nil {
			t.Errorf("%q was read as %v", in, c)
		}
	}
}

func TestCodesCoversEveryModifier(t *testing.T) {
	got := Chord{Mods: 0xFF, Key: 0x04}.Codes()
	want := []byte{0xE0, 0xE1, 0xE2, 0xE3, 0xE4, 0xE5, 0xE6, 0xE7, 0x04}
	if !bytes.Equal(got, want) {
		t.Errorf("got %x, want %x", got, want)
	}
}

func TestKeyCodesAreUnique(t *testing.T) {
	seen := map[byte]string{}
	for _, k := range keys {
		if other, ok := seen[k.code]; ok {
			t.Errorf("%s and %s share code %#x", k.name, other, k.code)
		}
		seen[k.code] = k.name
	}
	if len(keys) != 26+10+24+17 {
		t.Errorf("%d keys", len(keys))
	}
}
