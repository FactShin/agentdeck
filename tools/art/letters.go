package main

import "strings"

// The lettering is drawn for agentdeck as single lines, like the engraving on
// an instrument panel. The top of a capital is at 0, the base line at 20, and
// the lower case letters begin at 8.
const (
	capHeight = 20.0
	spaceWide = 17.0
	between   = 5.2 // room between two letters
)

type glyph struct {
	wide float64
	path path
}

var letters = func() map[rune]glyph {
	out := map[rune]glyph{}
	add := func(r rune, wide float64, d string) { out[r] = glyph{wide, parse(d)} }

	add('A', 13, "M0 20 V6.5 A6.5 6.5 0 0 1 13 6.5 V20 M0 13 H13")
	add('B', 12.2, "M0 0 H7 A4.75 4.75 0 0 1 7 9.5 H0 M7 9.5 A5.25 5.25 0 0 1 7 20 H0 V0")
	add('C', 13, "M13 6.5 A6.5 6.5 0 0 0 0 6.5 V13.5 A6.5 6.5 0 0 0 13 13.5")
	add('D', 13, "M0 0 H5.5 A7.5 7.5 0 0 1 13 7.5 V12.5 A7.5 7.5 0 0 1 5.5 20 H0 Z")
	add('E', 11, "M11 0 H5 A5 5 0 0 0 0 5 V15 A5 5 0 0 0 5 20 H11 M0 10 H9.5")
	add('F', 11, "M11 0 H5 A5 5 0 0 0 0 5 V20 M0 10 H9.5")
	add('G', 13, "M13 6.5 A6.5 6.5 0 0 0 0 6.5 V13.5 A6.5 6.5 0 0 0 13 13.5 V11 H7.5")
	add('H', 13, "M0 0 V20 M13 0 V20 M0 10 H13")
	add('I', 0, "M0 0 V20")
	add('J', 10, "M10 0 V15 A5 5 0 0 1 0 15")
	add('K', 12.5, "M0 0 V20 M12 0 L0 12 M4.5 7.5 L12.5 20")
	add('L', 10.5, "M0 0 V15 A5 5 0 0 0 5 20 H10.5")
	add('M', 18, "M0 20 V4.5 A4.5 4.5 0 0 1 9 4.5 V20 M9 4.5 A4.5 4.5 0 0 1 18 4.5 V20")
	add('N', 13, "M0 20 V0 L13 20 V0")
	add('O', 13, "M0 6.5 A6.5 6.5 0 0 1 13 6.5 V13.5 A6.5 6.5 0 0 1 0 13.5 Z")
	add('P', 12.5, "M0 20 V0 H7 A5.5 5.5 0 0 1 7 11 H0")
	add('Q', 13.5, "M0 6.5 A6.5 6.5 0 0 1 13 6.5 V13.5 A6.5 6.5 0 0 1 0 13.5 Z M8 14.5 L13.5 20.5")
	add('R', 12.5, "M0 20 V0 H7 A5.5 5.5 0 0 1 7 11 H0 M6.5 11 L12.5 20")
	add('S', 12, "M12 5 A5 5 0 0 0 7 0 H5 A5 5 0 0 0 5 10 H7 A5 5 0 0 1 7 20 H5 A5 5 0 0 1 0 15")
	add('T', 13, "M0 0 H13 M6.5 0 V20")
	add('U', 13, "M0 0 V13.5 A6.5 6.5 0 0 0 13 13.5 V0")
	add('V', 13, "M0 0 L6.5 20 L13 0")
	add('W', 18, "M0 0 L4.5 20 L9 3 L13.5 20 L18 0")
	add('X', 13, "M0 0 L13 20 M13 0 L0 20")
	add('Y', 13, "M0 0 L6.5 10 L13 0 M6.5 10 V20")
	add('Z', 12, "M0 0 H12 L0 20 H12")

	add('a', 12, "M12 8 V20 M12 14 A6 6 0 0 0 0 14 A6 6 0 0 0 12 14")
	add('b', 12, "M0 0 V20 M0 14 A6 6 0 0 1 12 14 A6 6 0 0 1 0 14")
	add('c', 11, "M11 10.7 A6 6 0 1 0 11 17.3")
	add('d', 12, "M12 0 V20 M12 14 A6 6 0 0 0 0 14 A6 6 0 0 0 12 14")
	add('e', 12, "M0 14 H12 A6 6 0 1 0 10.6 17.9")
	add('f', 9, "M9 0 H8 A4.5 4.5 0 0 0 3.5 4.5 V20 M0 8 H8")
	add('g', 12, "M12 8 V20.5 A5.5 5.5 0 0 1 1.5 23 M12 14 A6 6 0 0 0 0 14 A6 6 0 0 0 12 14")
	add('h', 11, "M0 0 V20 M0 13.5 A5.5 5.5 0 0 1 11 13.5 V20")
	add('i', 0, "M0 8 V20 M0 2.4 V2.5")
	add('j', 4, "M4 8 V22 A4 4 0 0 1 0 26 M4 2.4 V2.5")
	add('k', 10.5, "M0 0 V20 M10 8 L0 15.5 M4 12.5 L10.5 20")
	add('l', 4, "M0 0 V16 A4 4 0 0 0 4 20")
	add('m', 18, "M0 8 V20 M0 12.5 A4.5 4.5 0 0 1 9 12.5 V20 M9 12.5 A4.5 4.5 0 0 1 18 12.5 V20")
	add('n', 11, "M0 8 V20 M0 13.5 A5.5 5.5 0 0 1 11 13.5 V20")
	add('o', 12, "M0 14 A6 6 0 0 1 12 14 A6 6 0 0 1 0 14 Z")
	add('p', 12, "M0 8 V26 M0 14 A6 6 0 0 1 12 14 A6 6 0 0 1 0 14")
	add('q', 12, "M12 8 V26 M12 14 A6 6 0 0 0 0 14 A6 6 0 0 0 12 14")
	add('r', 7.5, "M0 8 V20 M0 13.5 A5.5 5.5 0 0 1 5.5 8 H7.5")
	add('s', 10, "M10 11 A3 3 0 0 0 7 8 H3 A3 3 0 0 0 3 14 H7 A3 3 0 0 1 7 20 H3 A3 3 0 0 1 0 17")
	add('t', 9, "M3.5 2.5 V15.5 A4.5 4.5 0 0 0 8 20 H9 M0 8 H8.5")
	add('u', 11, "M0 8 V14.5 A5.5 5.5 0 0 0 11 14.5 M11 8 V20")
	add('v', 11, "M0 8 L5.5 20 L11 8")
	add('w', 16, "M0 8 L4 20 L8 10 L12 20 L16 8")
	add('x', 10.5, "M0 8 L10.5 20 M10.5 8 L0 20")
	add('y', 11.5, "M0 8 L6 20 M11.5 8 L4 26")
	add('z', 10, "M0 8 H10 L0 20 H10")

	add('0', 12, "M0 6 A6 6 0 0 1 12 6 V14 A6 6 0 0 1 0 14 Z M4.2 12.6 L7.8 7.4")
	add('1', 9, "M1 4.5 L5.5 0 V20 M1 20 H10")
	add('2', 12, "M0 6 A6 6 0 0 1 12 6 C12 11 0 13.5 0 20 H12")
	add('3', 12, "M1 0 H11 L5.6 8 A6 6 0 1 1 0.4 16.3")
	add('4', 12.5, "M9 20 V0 L0 14 H12.5")
	add('5', 11.8, "M11 0 H1.2 V8.5 H6 A5.75 5.75 0 0 1 6 20 A6.2 6.2 0 0 1 0 16.8")
	add('6', 12, "M9.5 0 C4 2.5 0 7.5 0 14 A6 6 0 0 0 12 14 A6 6 0 0 0 0 14")
	add('7', 12, "M0 0 H12 L4.5 20")
	add('8', 11, "M5.5 9 A4.5 4.5 0 0 1 5.5 0 A4.5 4.5 0 0 1 5.5 9 A5.5 5.5 0 0 0 5.5 20 A5.5 5.5 0 0 0 5.5 9")
	add('9', 12, "M2.5 20 C8 17.5 12 12.5 12 6 A6 6 0 0 0 0 6 A6 6 0 0 0 12 6")

	add('.', 0, "M0 19.9 V20")
	add(',', 1, "M1 19.6 L0 23")
	add(':', 0, "M0 10.4 V10.5 M0 19.9 V20")
	add(';', 1, "M1 10.4 V10.5 M1 19.6 L0 23")
	add('-', 7, "M0 12 H7")
	add('_', 11, "M0 22 H11")
	add('/', 9, "M0 22 L9 -2")
	add('\\', 9, "M0 -2 L9 22")
	add('(', 4, "M4 -2 A15 15 0 0 0 4 22")
	add(')', 4, "M0 -2 A15 15 0 0 1 0 22")
	add('[', 4, "M4 -2 H0 V22 H4")
	add(']', 4, "M0 -2 H4 V22 H0")
	add('{', 6, "M6 -2 A3.5 3.5 0 0 0 2.5 1.5 V7 A3 3 0 0 1 0 10 A3 3 0 0 1 2.5 13 V18.5 A3.5 3.5 0 0 0 6 22")
	add('}', 6, "M0 -2 A3.5 3.5 0 0 1 3.5 1.5 V7 A3 3 0 0 0 6 10 A3 3 0 0 0 3.5 13 V18.5 A3.5 3.5 0 0 1 0 22")
	add('<', 9, "M9 5 L0 12 L9 19")
	add('>', 9, "M0 5 L9 12 L0 19")
	add('=', 10, "M0 9 H10 M0 15 H10")
	add('+', 11, "M0 12 H11 M5.5 6.5 V17.5")
	add('*', 8, "M4 1 V10 M0 3.2 L8 7.8 M8 3.2 L0 7.8")
	add('!', 0, "M0 0 V13.5 M0 19.9 V20")
	add('?', 10.5, "M0 5.2 A5.25 5.25 0 1 1 5.25 10.5 V13.5 M5.25 19.9 V20")
	add('\'', 0, "M0 0 V5")
	add('"', 5, "M0 0 V5 M5 0 V5")
	add('&', 13.5, "M13.5 20 L3.2 7 A4.2 4.2 0 1 1 9.6 7 L2 12 A5 5 0 0 0 5 20 C10 20 12.5 16 13 11")
	add('#', 13, "M4.5 1 L2.5 19 M10.5 1 L8.5 19 M0 7 H13 M0 13 H13")
	add('%', 14, "M12.5 0 L1.5 20 M0 3.5 A3.5 3.5 0 0 1 7 3.5 A3.5 3.5 0 0 1 0 3.5 M7 16.5 A3.5 3.5 0 0 1 14 16.5 A3.5 3.5 0 0 1 7 16.5")
	add('~', 11, "M0 13 A3 3 0 0 1 5.5 12 A3 3 0 0 0 11 11")
	add('|', 0, "M0 -2 V22")
	add('$', 12, "M12 5 A5 5 0 0 0 7 0 H5 A5 5 0 0 0 5 10 H7 A5 5 0 0 1 7 20 H5 A5 5 0 0 1 0 15 M6 -3 V23")
	add('→', 15, "M0 12 H15 M9.5 6.5 L15 12 L9.5 17.5")
	add('←', 15, "M15 12 H0 M5.5 6.5 L0 12 L5.5 17.5")
	add('✓', 14, "M0 12 L5 18 L14 4")
	add('Ω', 14, "M0 20 H4.5 A7 7 0 1 1 9.5 20 H14")
	add('µ', 11, "M0 8 V26 M0 14.5 A5.5 5.5 0 0 0 11 14.5 M11 8 V20")
	add('×', 10, "M0 7 L10 17 M10 7 L0 17")
	add('·', 0, "M0 11.9 V12")
	return out
}()

// text sets one line with its left end at 0 and the top of the capitals at 0.
// Tracking is added to the normal room between letters.
func text(s string, size, tracking float64) (path, float64) {
	var out path
	x := 0.0
	for i, r := range s {
		if r == ' ' {
			x += spaceWide + tracking
			continue
		}
		g, ok := letters[r]
		if !ok {
			panic("no letter for " + string(r) + " in " + s)
		}
		if i > 0 && !strings.HasSuffix(s[:i], " ") {
			x += between + tracking
		}
		out = append(out, g.path.moved(x, 0)...)
		x += g.wide
	}
	f := size / capHeight
	return out.scaled(f), x * f
}
