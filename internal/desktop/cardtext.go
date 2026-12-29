package desktop

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// visibleText writes out every character that would otherwise be invisible or
// change how the text around it reads, so that a command cannot look like a
// different one. With lines set, line breaks stay line breaks.
func visibleText(s string, lines bool) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' && lines, r == ' ':
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case isHidden(r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isHidden(r rune) bool {
	const blankBraille = '\u2800'
	return r == blankBraille || !unicode.IsGraphic(r) || unicode.Is(unicode.Z, r) ||
		unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

type wrappedLine struct {
	text string
	// continued is true when the line belongs to the one before it. A real
	// line break can start a new command, so the two must look different.
	continued bool
}

// wrapText breaks text to fit: first is the room for the start of each line
// and rest the room for its continuations. Nothing is dropped, not even
// spaces. It returns false if that takes more than limit lines, or if a single
// character is wider than the room.
func wrapText(text string, first, rest, limit int, width func(string) int) ([]wrappedLine, bool) {
	var out []wrappedLine
	for _, line := range strings.Split(text, "\n") {
		runes := []rune(line)
		room, continued := first, false
		for {
			n := fitting(runes, room, width)
			if n == 0 && len(runes) > 0 || len(out) == limit {
				return nil, false
			}
			if n < len(runes) {
				n = breakBefore(runes, n)
			}
			out = append(out, wrappedLine{string(runes[:n]), continued})
			runes = runes[n:]
			if len(runes) == 0 {
				break
			}
			room, continued = rest, true
		}
	}
	return out, true
}

// fitting returns how many characters fit in room.
func fitting(runes []rune, room int, width func(string) int) int {
	fits := func(n int) bool { return width(string(runes[:n])) <= room }
	// Grow first, so that a very long line is never measured as a whole.
	limit := 32
	for limit < len(runes) && fits(limit) {
		limit *= 2
	}
	limit = min(limit, len(runes))
	return sort.Search(limit, func(n int) bool { return !fits(n + 1) })
}

// breakBefore moves a break at n back to just after a space if one is near,
// and never puts an accent on a line of its own.
func breakBefore(runes []rune, n int) int {
	for i := n; i > n/2; i-- {
		if runes[i-1] == ' ' {
			return i
		}
	}
	for n > 1 && unicode.Is(unicode.M, runes[n]) {
		n--
	}
	return n
}
