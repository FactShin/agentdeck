package desktop

import (
	"fmt"
	"strings"
)

// Sizes in units of 1/96 inch, which is one pixel on a screen at 100 %.
const (
	cardNarrow  = 440
	cardMedium  = 640
	cardPadding = 16
	cardMargin  = 16 // to the edges of the screen
	boxPadding  = 10
	blockGap    = 8
	barHeight   = 4
)

// ruler measures text for one screen.
type ruler interface {
	width(style textStyle, s string) int
	lineHeight(style textStyle) int
	px(units int) int
	// unclear reports whether a character that is not ASCII looks like one that
	// is, or like nothing at all.
	unclear(style textStyle, r rune) bool
}

type cardLine struct {
	wrappedLine
	style textStyle
	x, y  int
}

// cardBox is the shaded area behind a command or a warning.
type cardBox struct {
	style       textStyle
	top, bottom int
}

type cardPage struct {
	width, height int
	lines         []cardLine
	boxes         []cardBox
	countdown     int // y of the countdown line, or -1
	complete      bool
}

// fitCard lays the card out in at most maxWidth by maxHeight pixels. It gets
// wider before it gets tall. If the text does not fit at all, the page says so
// and complete is false.
func fitCard(c CardContent, r ruler, maxWidth, maxHeight int) cardPage {
	for _, height := range []int{maxHeight / 2, maxHeight} {
		for _, width := range []int{r.px(cardNarrow), r.px(cardMedium), maxWidth} {
			page, ok := layoutCard(c, r, min(width, maxWidth), height, false)
			if ok {
				return page
			}
		}
	}
	page, _ := layoutCard(c, r, min(r.px(cardNarrow), maxWidth), maxHeight, true)
	page.complete = false
	return page
}

func layoutCard(c CardContent, r ruler, width, maxHeight int, tooLong bool) (cardPage, bool) {
	list, complete := c.blocks(tooLong, r.unclear)
	page := cardPage{width: width, countdown: -1, complete: complete}
	pad, gap := r.px(cardPadding), r.px(blockGap)

	y := pad
	for i, b := range list {
		if i > 0 {
			y += gap
		}
		x, room := pad, width-2*pad
		boxed := b.style == styleCode || b.style == styleWarning
		if boxed {
			page.boxes = append(page.boxes, cardBox{b.style, y, 0})
			x += r.px(boxPadding)
			room -= 2 * r.px(boxPadding)
			y += r.px(boxPadding)
		}
		indent := 0
		if b.style == styleCode {
			indent = r.width(styleCode, continuedMark+" ")
		}
		measure := func(s string) int { return r.width(b.style, s) }
		limit := max(maxHeight-y, 0) / r.lineHeight(b.style)
		lines, ok := wrapText(b.text, room, room-indent, limit, measure)
		if !ok {
			return page, false
		}
		for _, l := range lines {
			line := cardLine{wrappedLine: l, style: b.style, x: x, y: y}
			if l.continued {
				line.x += indent
			}
			page.lines = append(page.lines, line)
			y += r.lineHeight(b.style)
		}
		if boxed {
			y += r.px(boxPadding)
			page.boxes[len(page.boxes)-1].bottom = y
		}
		if y > maxHeight {
			return page, false
		}
	}
	if !c.Deadline.IsZero() {
		y += gap
		page.countdown = y
		y += r.lineHeight(styleDim)
	}
	page.height = y + pad
	return page, page.height <= maxHeight
}

// continuedMark stands before a line that was wrapped to fit. It has to be a
// character that Consolas can draw.
const continuedMark = "\u2514"

var corners = []string{"top-left", "top-right", "bottom-left", "bottom-right"}

func checkCorner(corner string) error {
	for _, c := range corners {
		if c == corner {
			return nil
		}
	}
	return fmt.Errorf("unknown card corner %q, use %s", corner, strings.Join(corners, ", "))
}

// area is a rectangle on the screen in pixels.
type area struct{ left, top, right, bottom int }

func (a area) width() int  { return a.right - a.left }
func (a area) height() int { return a.bottom - a.top }

// place puts a card of the given size into a corner of the work area.
func place(corner string, work area, width, height, margin int) area {
	x, y := work.left+margin, work.top+margin
	if strings.HasSuffix(corner, "right") {
		x = work.right - margin - width
	}
	if strings.HasPrefix(corner, "bottom") {
		y = work.bottom - margin - height
	}
	return area{x, y, x + width, y + height}
}
