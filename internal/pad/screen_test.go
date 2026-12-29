package pad

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

func TestScreenLines(t *testing.T) {
	now := time.Now()
	request := func(change func(*engine.Showing)) engine.View {
		v := asking("7be1", "Bash", "npm run build && npm publish", now.Add(42500*time.Millisecond))
		change(v.Showing)
		return v
	}
	session := engine.View{Selected: 1, Waiting: 2, Showing: &engine.Showing{
		Session: engine.SessionInfo{Ref: engine.SessionRef{Machine: "laptop", Tool: wire.Codex}, Folder: "api-server"},
		State:   engine.StateScreen,
	}}
	tests := []struct {
		name string
		view engine.View
		want []string
		tag  string
	}{
		{"nothing", engine.View{}, []string{"No session selected"}, ""},
		{"nothing, others wait", engine.View{Waiting: 2}, []string{"No session selected", "", "2 waiting for you"}, ""},
		{"session", session, []string{"Codex on laptop", "api-server", "Answer on computer", "", "2 more waiting"}, ""},
		{"request", request(func(s *engine.Showing) { s.Queued = 2 }), []string{
			"Claude on this PC", "web-shop", "42 s left, 2 queued", "Asks for Bash:",
			"npm run build && npm", " publish",
		}, "7be1"},
		{"summary that adds something", request(func(s *engine.Showing) {
			s.Request.Summary, s.Deadline = "main.go", now.Add(9*time.Minute-1)
		}), []string{
			"Claude on this PC", "web-shop", "8 min left", "Asks for Bash:",
			"main.go", "npm run build && npm", " publish",
		}, "7be1"},
		{"no details", request(func(s *engine.Showing) { s.Request.Detail = " \n" }), []string{
			"Claude on this PC", "web-shop", "42 s left", "Asks for Bash:", ` \n`, "more, see card",
		}, ""},
		{"not answerable", request(func(s *engine.Showing) { s.Request.Answerable = false }), []string{
			"Claude on this PC", "web-shop", "42 s left", "Asks for Bash:",
			"npm run build && npm", " publish", "more, see card",
		}, ""},
		{"no plain ASCII", request(func(s *engine.Showing) {
			s.Request.Detail = "echo \u0430\u202e\t\x1b\xff\r\nrm \U0001f600 \"\\\""
			s.Deadline = now.Add(-time.Second)
		}), []string{
			"Claude on this PC", "web-shop", "0 s left", "Asks for Bash:",
			`echo \u0430\u202e\t`, `\x1b\xff\r\n`, `rm \U0001f600 "\"`,
		}, "7be1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for len(tt.want) < screenRows {
				tt.want = append(tt.want, "")
			}
			rows, tag := layout(tt.view, now)
			if !slices.Equal(rows, tt.want) {
				t.Errorf("rows:\n%q\nwant:\n%q", rows, tt.want)
			}
			if tag != tt.tag {
				t.Errorf("tag = %q, want %q", tag, tt.tag)
			}
		})
	}
}

func TestScreenCountsAsShownOnlyWhenAllOfItFits(t *testing.T) {
	now := time.Now()
	room := (screenRows - 4) * screenCols
	rows, tag := layout(asking("7be1", "Bash", strings.Repeat("x", room), now), now)
	if tag != "7be1" || rows[screenRows-1] != strings.Repeat("x", screenCols) {
		t.Errorf("a request that just fits: tag %q, last row %q", tag, rows[screenRows-1])
	}
	rows, tag = layout(asking("7be1", "Bash", strings.Repeat("x", room)+"!", now), now)
	if tag != "" || rows[screenRows-1] != seeCard {
		t.Errorf("a request that is one too long: tag %q, last row %q", tag, rows[screenRows-1])
	}
	v := asking("7be1", "Bash", "ls", now)
	v.Showing.Session.Folder = strings.Repeat("f", 400)
	if rows, tag = layout(v, now); tag != "" || rows[screenRows-1] != seeCard {
		t.Errorf("a folder that hides the command: tag %q, last row %q", tag, rows[screenRows-1])
	}
}

// A summary may name a file whose name is also a word of the detail.
func TestScreenKeepsTheSummary(t *testing.T) {
	now := time.Now()
	v := asking("7be1", "Edit", "Edits the file, 2 lines", now)
	v.Showing.Request.Summary = "file"
	if rows, _ := layout(v, now); !slices.Contains(rows, "file") {
		t.Errorf("the summary is missing: %q", rows)
	}
	v.Showing.Request.Summary = v.Showing.Request.Detail
	if rows, _ := layout(v, now); strings.Count(strings.Join(rows, ""), "Edits") != 1 {
		t.Errorf("the same text is there twice: %q", rows)
	}
}

// Whatever the text is, it has to fit the screen and the message size, and a
// request counts as shown only if nothing of it is missing.
func TestScreenWithRandomText(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	random := rand.New(rand.NewPCG(seed, 1))
	alphabet := []string{"a", " ", `"`, `\`, "<", "\n", "\t", "\x00", "\xc3", "\u00e9", "\u200b", "\U0001f600", "~", "\x7f"}
	text := func(limit int) string {
		var b strings.Builder
		for range random.IntN(limit) {
			b.WriteString(alphabet[random.IntN(len(alphabet))])
		}
		return b.String()
	}
	now := time.Now()
	for range 3000 {
		v := asking("7be1", text(20), text(200), now.Add(time.Duration(random.IntN(600))*time.Second))
		v.Showing.Session.Folder, v.Showing.Session.Ref.Machine = text(30), text(30)
		v.Showing.Queued = random.IntN(3)
		rows, tag := layout(v, now)
		if len(rows) != screenRows {
			t.Fatalf("seed %d: %d rows", seed, len(rows))
		}
		for _, row := range rows {
			if len(row) > screenCols || strings.Trim(row, printable) != "" {
				t.Fatalf("seed %d: bad row %q", seed, row)
			}
		}
		if _, err := drawing("4c1d", rows, tag); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		full := strings.Join(add(nil, v.Showing.Request.Detail), "")
		if tag != "" && !strings.HasSuffix(strings.Join(rows, ""), full) {
			t.Fatalf("seed %d: %q is incomplete but counts as shown", seed, rows)
		}
	}
}

var printable = func() string {
	s := ""
	for c := ' '; c <= '~'; c++ {
		s += string(c)
	}
	return s
}()

func TestStateMessage(t *testing.T) {
	var v engine.View
	for i, s := range []engine.State{engine.StateIdle, engine.StateScreen, engine.StateDone, engine.StateError, engine.StateNone, 'q'} {
		v.Keys[i] = engine.KeyView{State: s, Tool: wire.Codex}
	}
	v.Selected = 9
	v.Showing = &engine.Showing{Tag: strings.Repeat("a", maxTag+1)}
	if got, want := fmt.Sprintf("%+v", stateOf("4c1d", v)), "{T:st N:4c1d Keys:isde-- Tools:xxxx-- Sel:0 Tag:}"; got != want {
		t.Errorf("state = %s, want %s", got, want)
	}
}

func TestInputAge(t *testing.T) {
	seq, ms := int64(1), int64(490)
	m := message{T: "in", S: &seq, C: "c2", E: "down", Age: &ms}
	in, err := readInput(m, 20*time.Millisecond)
	if err != nil || in.Age != 510*time.Millisecond {
		t.Errorf("age = %v, %v, want 510ms", in.Age, err)
	}
	ms = 1 << 62
	if in, err = readInput(m, time.Second); err != nil || in.Age != maxAge {
		t.Errorf("age = %v, %v, want %v", in.Age, err, maxAge)
	}
}
