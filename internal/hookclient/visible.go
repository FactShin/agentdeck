package hookclient

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// hiddenNote goes in front of text in which something had to be escaped, so
// that a real character is not mistaken for a typed backslash code.
const hiddenNote = `Hidden characters are shown as codes such as \u200b.`

// visible writes every character that cannot be seen, or that changes how its
// neighbors are drawn, as an escape. That covers control characters,
// right-to-left overrides, zero-width characters and spaces that are not the
// plain space. Newlines and tabs stay as they are.
func visible(s string) string {
	return escape(s, "\n\t")
}

// visibleLine is visible for text that has to stay on one line.
func visibleLine(s string) string {
	return escape(s, "")
}

func escape(s, keep string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case canBeSeen(r) || strings.ContainsRune(keep, r):
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r > 0xffff:
			fmt.Fprintf(&b, `\U%08x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// blanks are ordinary characters whose drawing is empty.
const blanks = "\u2800\U00013441\U00013442\U00016fe4\U0001d159"

func canBeSeen(r rune) bool {
	return unicode.IsPrint(r) && // of all spaces this accepts only the plain one
		r != utf8.RuneError && // stands for bytes that were not valid text
		!strings.ContainsRune(blanks, r) &&
		!unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// emptyStretch finds white space that could push the rest of a request out of
// sight: more than two empty lines, or a gap wider than the card.
var emptyStretch = regexp.MustCompile(` {80}|\n(?:[\s\v]*\n){3}`)

// hasGap counts a tab as the four spaces that the card draws for it.
func hasGap(s string) bool {
	return emptyStretch.MatchString(strings.ReplaceAll(s, "\t", "    "))
}

// shorten cuts s to at most limit characters.
func shorten(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit-3]) + "..."
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// lines says "1 line" or "3 lines".
func lines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}
