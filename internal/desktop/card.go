package desktop

import (
	"fmt"
	"strings"
	"time"
)

// CardContent is what the pop-up card shows. The zero value hides the card.
//
// ToolName, Summary and Detail can hold private text. They are only drawn,
// never logged or written to disk.
type CardContent struct {
	Tag      string // the request on show, empty when nothing can be approved
	Tool     string // "claude" or "codex"
	Computer string // empty for this computer
	Folder   string
	ToolName string
	Summary  string
	Detail   string // the full command, or what is known about the change
	Deadline time.Time

	Queued        int // further requests from the same session
	OthersWaiting int // other sessions that need the user
	Warning       string
}

// CardEvents tell what the user can see. All of them have to be set.
type CardEvents struct {
	// Shown is called once the whole request with that tag is painted and can
	// be seen, and again if that is so again after Hidden.
	Shown func(tag string)
	// Hidden is called when that is no longer so: the card was hidden, changed
	// or closed, its time ran out, another window covers it, the session was
	// locked or the display went off.
	Hidden func()
	// TooLong is called for a request that the card cannot show in full. It
	// can be called more than once.
	TooLong func(tag string)
}

func (c CardContent) empty() bool { return c == CardContent{} }

// sameRequest reports whether approving means the same thing for both.
func (c CardContent) sameRequest(o CardContent) bool {
	return c.Tag == o.Tag && c.ToolName == o.ToolName && c.Summary == o.Summary &&
		c.Detail == o.Detail && c.Computer == o.Computer && c.Folder == o.Folder
}

const (
	textTooLong   = "Too long to show here. Answer at the computer."
	textNoDetails = "This request came without details. Answer at the computer."
	textApprove   = "Press Approve on the pad to allow this once."
	textTimeUp    = "Time is up. Answer at the computer."
)

// textStyle picks the font and color of a piece of text.
type textStyle int

const (
	styleTitle textStyle = iota
	styleText
	styleCode
	styleWarning
	styleDim
	styleCount
)

type block struct {
	style textStyle
	text  string
}

// blocks lists what the card says, top to bottom. With tooLong set it says
// that the request does not fit instead of showing a part of it. complete is
// false when the text does not tell the user everything about the request.
func (c CardContent) blocks(tooLong bool, unclear func(textStyle, rune) bool) (list []block, complete bool) {
	add := func(style textStyle, text string) {
		text = visibleText(text, style == styleCode, func(r rune) bool { return unclear(style, r) })
		if text != "" {
			list = append(list, block{style, text})
		}
	}
	request := c.Tag != ""
	hasDetails := strings.TrimSpace(c.Summary) != "" || strings.TrimSpace(c.Detail) != ""

	add(styleTitle, c.title())
	switch {
	case tooLong:
		add(styleWarning, textTooLong)
	case request && !hasDetails:
		add(styleText, c.toolLine())
		add(styleWarning, textNoDetails)
	default:
		add(styleText, c.toolLine())
		if c.Summary != c.Detail {
			add(styleText, c.Summary)
		}
		add(styleCode, strings.TrimRight(c.Detail, "\r\n"))
	}
	complete = !tooLong && (hasDetails || !request)

	add(styleWarning, c.Warning)
	if request && complete {
		add(styleText, textApprove)
	}
	add(styleDim, c.queueLine())
	return list, complete
}

func (c CardContent) title() string {
	name := c.Tool
	switch c.Tool {
	case "claude":
		name = "Claude Code"
	case "codex":
		name = "Codex"
	}
	parts := []string{name}
	if c.Folder != "" {
		parts = append(parts, c.Folder)
	}
	if c.Computer != "" {
		parts = append(parts, "on "+c.Computer)
	}
	return strings.Join(parts, "  \u00b7  ")
}

func (c CardContent) toolLine() string {
	if c.ToolName == "" {
		return ""
	}
	return "Wants to use " + c.ToolName
}

func (c CardContent) queueLine() string {
	var parts []string
	if c.Queued > 0 {
		parts = append(parts, fmt.Sprintf("%d more from this session", c.Queued))
	}
	switch {
	case c.OthersWaiting == 1:
		parts = append(parts, "1 other session is waiting")
	case c.OthersWaiting > 1:
		parts = append(parts, fmt.Sprintf("%d other sessions are waiting", c.OthersWaiting))
	}
	return strings.Join(parts, "  \u00b7  ")
}

// countdownText says how long is left. It rounds up, so it never shows zero
// while there is still time.
func countdownText(left time.Duration) string {
	if left <= 0 {
		return textTimeUp
	}
	seconds := int((left + time.Second - 1) / time.Second)
	if seconds < 60 {
		return fmt.Sprintf("Moves to the computer in %d s", seconds)
	}
	return fmt.Sprintf("Moves to the computer in %d:%02d", seconds/60, seconds%60)
}
