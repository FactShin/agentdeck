package app

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"agentdeck/internal/config"
	"agentdeck/internal/engine"
	"agentdeck/internal/pad"
	"agentdeck/internal/sim"
	"agentdeck/internal/wire"
)

// still is a hub whose loop does not run, so a test can choose the time.
type still struct {
	t *testing.T
	*Hub
	now     time.Time
	answers map[string]wire.Decision
}

func newStill(t *testing.T) *still {
	t.Helper()
	h, err := NewHub(HubOptions{
		Home: t.TempDir(), Config: config.Default(), Finder: sim.New(sim.Options{}).Finder(), Sandbox: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.card = &fakeCard{}
	s := &still{t: t, Hub: h, now: time.Now(), answers: map[string]wire.Decision{}}
	h.setPad(s.now, engine.PadStatus{Connected: true, HasScreen: true})
	return s
}

func (s *still) ask(session, id string) {
	s.t.Helper()
	ev := wire.Event{
		V: wire.Version, Tool: wire.Claude, Session: session, Kind: wire.KindAsk, Cwd: "/home/you/web-shop",
		Fingerprint: id,
		Request:     &wire.Request{ID: id, ToolName: "Bash", Summary: "x", Detail: "npm test", Answerable: true, WaitMS: 60_000},
	}
	s.Hub.answers[engine.RequestRef{ID: id}] = func(d wire.Decision) { s.answers[id] = d }
	s.carryOut(s.engine.Event(s.now, thisComputer, ev))
	if _, refused := s.answers[id]; refused {
		s.t.Fatalf("%s was not held", id)
	}
}

func (s *still) tag() string {
	if v := s.engine.View(s.now).Showing; v != nil {
		return v.Tag
	}
	return ""
}

func (s *still) input(c engine.Control, kind engine.InputKind) {
	s.carryOut(s.engine.Input(s.now, engine.Input{Control: c, Kind: kind, Tag: s.tag()}))
}

func (s *still) tap(c engine.Control) {
	s.input(c, engine.Down)
	s.now = s.now.Add(50 * time.Millisecond)
	s.input(c, engine.Up)
}

const (
	first  = "00000000-request-1"
	second = "00000000-request-2"
)

// The pad's screen still has the first request while only the card shows the
// second. When the card is covered, nothing shows the second one.
func TestAnOlderRequestOnAnotherViewDoesNotCount(t *testing.T) {
	s := newStill(t)
	s.ask(shopID, first)
	s.ask(shopID, second)
	s.tap("a1")
	s.setShown(s.now, viewScreen, s.tag())
	s.now = s.now.Add(time.Second)
	s.tap("c2")
	if s.answers[first] != wire.Allow {
		t.Fatal("the first request was not approved")
	}

	s.setShown(s.now, viewCard, s.tag())
	s.setShown(s.now, viewCard, "")
	s.now = s.now.Add(time.Second)
	s.tap("c2")
	if d, answered := s.answers[second]; answered {
		t.Fatalf("a request that nothing shows was answered with %q", d)
	}

	s.setShown(s.now, viewCard, s.tag())
	s.now = s.now.Add(time.Second)
	s.tap("c2")
	if s.answers[second] != wire.Allow {
		t.Error("the second request could not be approved once it was on show")
	}
}

// A view that never noticed the change does not report the request again.
func TestAwayAndBackStaysOnShow(t *testing.T) {
	s := newStill(t)
	s.ask(shopID, first)
	s.ask(serverID, second)
	s.tap("a1")
	s.setShown(s.now, viewCard, s.tag())
	s.tap("a2")
	s.tellShown(s.now)
	s.tap("a1")
	s.tellShown(s.now)
	s.now = s.now.Add(time.Second)
	s.tap("c2")
	if s.answers[first] != wire.Allow || len(s.answers) != 1 {
		t.Errorf("answers %v", s.answers)
	}
}

// If a release went missing, the tap would look like a hold.
func TestLostInputForgetsWhatIsDown(t *testing.T) {
	s := newStill(t)
	s.ask(shopID, first)
	s.tap("a1")
	s.setShown(s.now, viewCard, s.tag())
	s.now = s.now.Add(time.Second)
	s.input("c3", engine.Down) // holding it hands the request to the screen
	s.padEvent(pad.InputLost{})
	(<-s.calls)(s.now)
	for range 20 {
		s.now = s.now.Add(tickEvery)
		s.carryOut(s.engine.Tick(s.now))
	}
	if d, answered := s.answers[first]; answered {
		t.Fatalf("the request was answered with %q", d)
	}
	s.tap("c2")
	if s.answers[first] != wire.Allow {
		t.Error("the request could not be approved afterwards")
	}
}
