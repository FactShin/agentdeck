package wire

import (
	"strings"
	"testing"
)

const testID = "0000000000000001"

func TestAnswerForOnlyTrustsItsOwnReply(t *testing.T) {
	cases := []struct {
		name  string
		reply *Reply
		id    string
		want  Decision
	}{
		{"allow", &Reply{Version, testID, Allow}, testID, Allow},
		{"deny", &Reply{Version, testID, Deny}, testID, Deny},
		{"none", &Reply{Version, testID, NoDecision}, testID, NoDecision},
		{"nil", nil, testID, NoDecision},
		{"other request", &Reply{Version, "0000000000000002", Allow}, testID, NoDecision},
		{"empty ids", &Reply{Version, "", Allow}, "", NoDecision},
		{"other version", &Reply{Version + 1, testID, Allow}, testID, NoDecision},
		{"unknown word", &Reply{Version, testID, "ALLOW"}, testID, NoDecision},
	}
	for _, c := range cases {
		if got := c.reply.AnswerFor(c.id); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	good := func() Event {
		return Event{V: Version, Tool: Claude, Session: "s1", Kind: KindWorking}
	}
	if e := good(); e.Validate() != nil {
		t.Fatalf("good event refused: %v", e.Validate())
	}
	bad := map[string]func(*Event){
		"version":          func(e *Event) { e.V = 0 },
		"tool":             func(e *Event) { e.Tool = "other" },
		"no session":       func(e *Event) { e.Session = "" },
		"long session":     func(e *Event) { e.Session = strings.Repeat("a", 129) },
		"long folder":      func(e *Event) { e.Cwd = strings.Repeat("a", 4097) },
		"kind":             func(e *Event) { e.Kind = "allow" },
		"ask, no request":  func(e *Event) { e.Kind = KindAsk },
		"request, no ask":  func(e *Event) { e.Request = &Request{ID: testID} },
		"short request id": func(e *Event) { e.Kind = KindAsk; e.Request = &Request{ID: "1"} },
	}
	for name, breakIt := range bad {
		e := good()
		breakIt(&e)
		if e.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestEncodeRefusesLongLines(t *testing.T) {
	if _, err := Encode(Request{Detail: strings.Repeat("x", MaxLine)}); err == nil {
		t.Error("a line over the limit was accepted")
	}
}
