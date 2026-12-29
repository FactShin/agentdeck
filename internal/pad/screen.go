package pad

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

// The pad's screen in characters.
const (
	screenCols = 20
	screenRows = 12
)

const seeCard = "more, see card"

// ScreenLines is the text for the pad's screen: always 12 rows of at most 20
// ASCII characters. A request that does not fit ends with "more, see card".
func ScreenLines(v engine.View, now time.Time) []string {
	rows, _ := layout(v, now)
	return rows
}

// layout returns the rows, and the tag of the request if all of it is on them.
func layout(v engine.View, now time.Time) (rows []string, tag string) {
	s := v.Showing
	switch {
	case s == nil:
		rows = add(rows, "No session selected")
		if v.Waiting > 0 {
			rows = add(append(rows, ""), fmt.Sprintf("%d waiting for you", v.Waiting))
		}
	case s.Tag == "":
		rows = add(add(title(s), stateText(s.State)), "")
		if v.Waiting > 0 {
			rows = add(append(rows, ""), fmt.Sprintf("%d more waiting", v.Waiting))
		}
	default:
		rows = request(s, now)
		if complete(s.Request) && len(rows) <= screenRows {
			tag = usableTag(s.Tag)
		} else {
			rows = append(rows[:min(len(rows), screenRows-1)], seeCard)
		}
	}
	rows = rows[:min(len(rows), screenRows)]
	for len(rows) < screenRows {
		rows = append(rows, "")
	}
	return rows, tag
}

// FitsScreen reports whether the pad's screen can show a request in full.
func FitsScreen(s engine.Showing, now time.Time) bool {
	_, tag := layout(engine.View{Showing: &s}, now)
	return tag != ""
}

func title(s *engine.Showing) []string {
	tool := "Claude"
	if s.Session.Ref.Tool == wire.Codex {
		tool = "Codex"
	}
	where := s.Session.Ref.Machine
	if where == "" {
		where = "this PC"
	}
	return add(add(nil, tool+" on "+where), s.Session.Folder)
}

func stateText(s engine.State) string {
	switch s {
	case engine.StateIdle:
		return "Ready"
	case engine.StateWorking:
		return "Working"
	case engine.StateAsking:
		return "Asking"
	case engine.StateScreen:
		return "Answer on computer"
	case engine.StateDone:
		return "Finished"
	case engine.StateError:
		return "Stopped by an error"
	}
	return ""
}

func request(s *engine.Showing, now time.Time) []string {
	left := timeLeft(s.Deadline, now)
	if s.Queued > 0 {
		left += fmt.Sprintf(", %d queued", s.Queued)
	}
	rows := add(title(s), left)
	rows = add(rows, "Asks for "+s.Request.ToolName+":")
	if s.Request.Summary != s.Request.Detail {
		rows = add(rows, s.Request.Summary)
	}
	return add(rows, s.Request.Detail)
}

// complete reports whether the request says everything the user has to see.
func complete(r wire.Request) bool {
	return r.Answerable && r.ToolName != "" && strings.TrimSpace(r.Detail) != ""
}

// timeLeft rounds down, so the pad never promises time that is not there. It
// counts in minutes at first to keep the screen from being redrawn each second.
func timeLeft(deadline, now time.Time) string {
	left := max(deadline.Sub(now), 0)
	if left >= time.Minute {
		return fmt.Sprintf("%d min left", left/time.Minute)
	}
	return fmt.Sprintf("%d s left", left/time.Second)
}

// add appends text to rows, cut into pieces that fit the screen. Nothing is
// left out: a line break is written as \n and then starts a new row, and
// anything that is not plain ASCII is written as an escape.
func add(rows []string, text string) []string {
	row := ""
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		piece := escape(r, text[:size])
		text = text[size:]
		if len(row)+len(piece) > screenCols {
			rows, row = append(rows, row), ""
		}
		row += piece
		if r == '\n' {
			rows, row = append(rows, row), ""
		}
	}
	if row != "" {
		rows = append(rows, row)
	}
	return rows
}

func escape(r rune, raw string) string {
	switch {
	case r >= ' ' && r <= '~':
		return raw
	case r == '\n':
		return `\n`
	case r == '\r':
		return `\r`
	case r == '\t':
		return `\t`
	case r == utf8.RuneError && len(raw) == 1, r < 0x80:
		return fmt.Sprintf(`\x%02x`, raw[0])
	case r > 0xffff:
		return fmt.Sprintf(`\U%08x`, r)
	default:
		return fmt.Sprintf(`\u%04x`, r)
	}
}

// ascii makes a short text from the pad safe to show.
func ascii(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		b.WriteString(escape(r, s[:size]))
		s = s[size:]
	}
	return b.String()
}
