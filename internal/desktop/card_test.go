package desktop

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// gridRuler gives every character the same width.
type gridRuler struct{ char, line int }

func (g gridRuler) width(_ textStyle, s string) int { return g.char * utf8.RuneCountInString(s) }
func (g gridRuler) lineHeight(textStyle) int        { return g.line }
func (g gridRuler) px(units int) int                { return units }
func (g gridRuler) unclear(textStyle, rune) bool    { return false }

var testRuler = gridRuler{8, 18}

func request(detail string) CardContent {
	return CardContent{Tag: "7be1", Tool: "claude", Folder: "web-shop", ToolName: "Bash", Summary: "Run the tests", Detail: detail}
}

func pageText(p cardPage, style textStyle) string {
	var b strings.Builder
	for _, l := range p.lines {
		if l.style == style {
			b.WriteString(l.text)
		}
	}
	return b.String()
}

func TestVisibleText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"plain", "go test ./...", "go test ./..."},
		{"accents and other scripts", "echo h\u00e9llo \u65e5\u672c \U0001f600", "echo h\u00e9llo \u65e5\u672c \U0001f600"},
		{"line breaks", "a\r\nb\nc", "a\nb\nc"},
		{"lone carriage return", "rm x\recho", "rm x<U+000D>echo"},
		{"tab", "a\tb", "a    b"},
		{"text direction", "a\u202eb", "a<U+202E>b"},
		{"zero width", "a\u200bb\ufeffc", "a<U+200B>b<U+FEFF>c"},
		{"odd spaces", "a\u00a0b\u3000c", "a<U+00A0>b<U+3000>c"},
		{"blank letters", "\u3164\uffa0\u2800\u115f", "<U+3164><U+FFA0><U+2800><U+115F>"},
		{"terminal codes", "\x1b[2K", "<U+001B>[2K"},
		{"tag characters", "\U000e0041", "<U+E0041>"},
	} {
		if got := visibleText(tc.in, true, clearLetters); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := visibleText("one\ntwo", false, clearLetters); got != "one<U+000A>two" {
		t.Errorf("line break in a single line: got %q", got)
	}
}

// clearLetters knows a few letters that look like Latin ones.
func clearLetters(r rune) bool {
	return strings.ContainsRune("\u0430\u0435\u043e\u0440\u0441\u2010", r)
}

func TestLookAlikes(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"one letter in a Latin word", "g\u043ethub.com", "g<U+043E>thub.com"},
		{"a whole word of them", "\u0441\u043e\u0440 a b", "<U+0441><U+043E><U+0440> a b"},
		{"a word nobody takes for Latin", "echo \u043f\u0440\u0438\u0432\u0435\u0442", "echo \u043f\u0440\u0438\u0432\u0435\u0442"},
		{"the next word counts on its own", "\u043f\u0440\u0438 \u0441\u0440", "\u043f\u0440\u0438 <U+0441><U+0440>"},
		{"a dash", "rm \u2010rf", "rm <U+2010>rf"},
		{"up to three accents", "e\u0301\u0302\u0303", "e\u0301\u0302\u0303"},
		{"a tower of them", "e\u0305\u0305\u0305\u0305\u0305x\u0305", "e\u0305\u0305\u0305<U+0305><U+0305>x\u0305"},
	} {
		if got := visibleText(tc.in, true, clearLetters); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestWrapKeepsEverything(t *testing.T) {
	width := func(s string) int { return utf8.RuneCountInString(s) }
	for _, text := range []string{
		"", "short", "exactly ten", strings.Repeat("x", 95),
		"git commit -m 'a long message with many words in it' && git push   --force",
		"first\n\n  third with more words than fit\n", "e\u0301" + strings.Repeat("e\u0301", 30),
	} {
		lines, ok := wrapText(text, 12, 10, 100, width)
		if !ok {
			t.Fatalf("%q did not fit", text)
		}
		var b strings.Builder
		for i, l := range lines {
			room := 10
			if !l.continued {
				room = 12
				if i > 0 {
					b.WriteByte('\n')
				}
			}
			if n := width(l.text); n > room {
				t.Errorf("line %q is %d wide, room for %d", l.text, n, room)
			}
			b.WriteString(l.text)
		}
		if b.String() != text {
			t.Errorf("wrapping changed the text: got %q, want %q", b.String(), text)
		}
	}
	if _, ok := wrapText("abc", 0, 0, 100, width); ok {
		t.Error("text fits where there is no room")
	}
	if _, ok := wrapText("a\nb\nc", 9, 9, 2, width); ok {
		t.Error("three lines fit in two")
	}
}

func TestWrapBreaksAtSpaces(t *testing.T) {
	lines, _ := wrapText("alpha beta gamma", 12, 12, 9, func(s string) int { return len(s) })
	if len(lines) != 2 || lines[0].text != "alpha beta " || lines[1].text != "gamma" || !lines[1].continued {
		t.Errorf("got %+v", lines)
	}
}

func TestFitCardShowsAllOrNothing(t *testing.T) {
	for _, n := range []int{1, 100, 1000, 3000, 20000} {
		detail := strings.Repeat("abcdefg ", n/8+1)
		page := fitCard(request(detail), testRuler, 1152, 624)
		if page.width > 1152 || page.height > 624 {
			t.Errorf("%d characters: page is %d x %d", n, page.width, page.height)
		}
		if page.complete != (pageText(page, styleCode) == detail) {
			t.Errorf("%d characters: complete is %v but the text does not agree", n, page.complete)
		}
		if !page.complete && !strings.Contains(pageText(page, styleWarning), textTooLong) {
			t.Errorf("%d characters: the card does not say that it is too long", n)
		}
		if n == 20000 && page.complete {
			t.Error("20000 characters can't fit")
		}
	}
}

func TestFitCardGetsWiderBeforeGivingUp(t *testing.T) {
	short := fitCard(request("ls"), testRuler, 1152, 624)
	long := fitCard(request(strings.Repeat("abcdefg ", 300)), testRuler, 1152, 624)
	if short.width != cardNarrow || long.width <= short.width || !long.complete {
		t.Errorf("widths %d and %d, complete %v", short.width, long.width, long.complete)
	}
}

func TestFitCardMarksWrappedLines(t *testing.T) {
	page := fitCard(request("one\n"+strings.Repeat("x", 80)), testRuler, 1152, 624)
	var code []cardLine
	for _, l := range page.lines {
		if l.style == styleCode {
			code = append(code, l)
		}
	}
	if len(code) != 3 || code[1].continued || !code[2].continued || code[2].x <= code[1].x {
		t.Errorf("got %+v", code)
	}
}

func TestCardWithoutDetailsIsNotComplete(t *testing.T) {
	c := request("")
	c.Summary = " "
	page := fitCard(c, testRuler, 1152, 624)
	if page.complete || !strings.Contains(pageText(page, styleWarning), textNoDetails) {
		t.Errorf("complete %v, warning %q", page.complete, pageText(page, styleWarning))
	}
	if strings.Contains(pageText(page, styleText), textApprove) {
		t.Error("the card offers Approve for a request without details")
	}
}

func TestCardText(t *testing.T) {
	c := request("npm test")
	c.Computer, c.Queued, c.OthersWaiting, c.Warning = "build-box", 1, 2, "The pad is locked."
	page := fitCard(c, testRuler, 1152, 624)
	all := ""
	for s := styleTitle; s < styleCount; s++ {
		all += pageText(page, s) + "\n"
	}
	for _, want := range []string{"Claude Code", "web-shop", "on build-box", "Wants to use Bash", "Run the tests",
		"npm test", "1 more from this session", "2 other sessions are waiting", "The pad is locked.", textApprove} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is missing in:\n%s", want, all)
		}
	}
}

func TestSameRequest(t *testing.T) {
	a := request("ls")
	b := a
	b.Queued, b.OthersWaiting, b.Warning, b.Deadline = 3, 1, "x", time.Now()
	if !a.sameRequest(b) {
		t.Error("counters made it another request")
	}
	b.Detail = "ls -a"
	if a.sameRequest(b) {
		t.Error("another command counts as the same request")
	}
	if !(CardContent{}).empty() || a.empty() {
		t.Error("empty is wrong")
	}
}

func TestCountdownText(t *testing.T) {
	for left, want := range map[time.Duration]string{
		-time.Second:             textTimeUp,
		0:                        textTimeUp,
		time.Millisecond:         "Moves to the computer in 1 s",
		28 * time.Second:         "Moves to the computer in 28 s",
		59*time.Second + 1:       "Moves to the computer in 1:00",
		9 * time.Minute:          "Moves to the computer in 9:00",
		65500 * time.Millisecond: "Moves to the computer in 1:06",
	} {
		if got := countdownText(left); got != want {
			t.Errorf("%v: got %q, want %q", left, got, want)
		}
	}
}

func TestPlace(t *testing.T) {
	work := area{-1920, 40, 0, 1080}
	for corner, want := range map[string]area{
		"top-left":     {-1904, 56, -1504, 256},
		"top-right":    {-416, 56, -16, 256},
		"bottom-left":  {-1904, 864, -1504, 1064},
		"bottom-right": {-416, 864, -16, 1064},
	} {
		if err := checkCorner(corner); err != nil {
			t.Error(err)
		}
		if got := place(corner, work, 400, 200, 16); got != want {
			t.Errorf("%s: got %+v, want %+v", corner, got, want)
		}
	}
	if checkCorner("middle") == nil {
		t.Error("an unknown corner was accepted")
	}
}

func TestColorsAreReadable(t *testing.T) {
	luminance := func(c color) float64 {
		part := func(shift int) float64 {
			v := float64(c>>shift&0xff) / 255
			if v <= 0.03928 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*part(16) + 0.7152*part(8) + 0.0722*part(0)
	}
	contrast := func(a, b color) float64 {
		x, y := luminance(a), luminance(b)
		return (max(x, y) + 0.05) / (min(x, y) + 0.05)
	}
	for name, p := range map[string]palette{"light": lightColors, "dark": darkColors} {
		for s := styleTitle; s < styleCount; s++ {
			back := p.back
			if s == styleCode || s == styleWarning {
				back = p.boxColor(s)
			}
			if got := contrast(p.textColor(s), back); got < 7 {
				t.Errorf("%s: text style %d has contrast %.1f, want 7", name, s, got)
			}
		}
		if got := contrast(p.dim, p.codeBack); got < 4.5 {
			t.Errorf("%s: the wrap mark has contrast %.1f, want 4.5", name, got)
		}
		if got := contrast(p.accent, p.track); got < 3 {
			t.Errorf("%s: the bar has contrast %.1f, want 3", name, got)
		}
	}
}

func TestCallQueueKeepsOrder(t *testing.T) {
	q := newCallQueue()
	got := make(chan int, 100)
	for i := range 100 {
		q.add(func() { got <- i })
	}
	q.close()
	for want := range 100 {
		if n := <-got; n != want {
			t.Fatalf("call %d came at place %d", n, want)
		}
	}
}
