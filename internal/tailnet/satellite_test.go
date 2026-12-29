package tailnet

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"agentdeck/internal/wire"
)

func TestHubFile(t *testing.T) {
	home := t.TempDir()
	if _, err := LoadHub(home); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("without a file got %v", err)
	}
	want := HubInfo{
		Addr:        netip.MustParseAddrPort("192.0.2.7:47615"),
		Fingerprint: mustIdentity(t).Fingerprint(),
		Name:        "laptop",
	}
	if err := SaveHub(home, writeFile, want); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadHub(home); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, bad := range []string{"", "{}", `{"addr":"192.0.2.7:1","fingerprint":"ab"}`} {
		if err := os.WriteFile(filepath.Join(home, hubFile), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadHub(home); err == nil || errors.Is(err, ErrNotJoined) {
			t.Errorf("%q gave %v", bad, err)
		}
	}
}

// Joining another hub, or a new address of the same one, needs no restart.
func TestSatelliteFollowsTheHubFile(t *testing.T) {
	noLeaks(t)
	first, second := startHub(t), startHub(t)
	home := t.TempDir()
	id := mustIdentity(t)
	s, _ := startSatellite(t, id, func() (HubInfo, error) { return LoadHub(home) })
	s.Event(event("a", wire.KindWorking))
	for _, h := range []*testHub{first, second} {
		info, err := join(t.Context(), h.code(t, "laptop", true), id, anyAddr, patient())
		if err != nil {
			t.Fatal(err)
		}
		if info.Name != "laptop" {
			t.Errorf("joined as %q", info.Name)
		}
		if err := SaveHub(home, writeFile, info); err != nil {
			t.Fatal(err)
		}
		h.next(t, "event")
	}
	first.next(t, "lost")
}

func TestSatelliteRefusesBadEvents(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, _ := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	bad := ask("a", 1)
	bad.Request.ID = "short"
	got := newAnswers()
	s.Ask(bad, got.give)
	got.want(t, wire.NoDecision)
	s.Ask(event("a", wire.KindDone), got.give)
	got.want(t, wire.NoDecision)
	s.Event(ask("a", 1)) // an ask nobody could answer
	s.Event(wire.Event{})
	h.quiet(t)

	// Two hooks with one id: the second gets no decision, the first keeps
	// waiting.
	first := newAnswers()
	s.Ask(ask("a", 1), first.give)
	s.Ask(ask("a", 1), got.give)
	got.want(t, wire.NoDecision)
	h.next(t, "ask").answer(wire.Allow)
	first.want(t, wire.Allow)
}

func TestStoppingAnswersHeldRequests(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	s, stop := startSatellite(t, h.paired(t, "laptop", true), h.info)
	connected(t, s)
	got := newAnswers()
	s.Ask(ask("a", 1), got.give)
	h.next(t, "ask")
	stop()
	got.want(t, wire.NoDecision)
	h.next(t, "gone")
	h.next(t, "lost")
	if s.Connected() {
		t.Fatal("still connected")
	}
}

// A process that was killed sends no event, and the hub can't see it.
func TestKilledAgentEnds(t *testing.T) {
	noLeaks(t)
	h := startHub(t)
	var killed atomic.Bool
	s, err := NewSatellite(SatelliteOptions{
		Identity: h.paired(t, "laptop", true), Hub: h.info, ForgetAfter: time.Hour, RemoteOK: anyAddr, timing: fast,
		Alive: func(pid int) bool { return pid != 7 || !killed.Load() },
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Problem(); got != "" {
		t.Errorf("a problem before the first try: %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	connected(t, s)
	for i, pid := range []int{7, 8, 0} {
		ev := event(string(rune('a'+i)), wire.KindWorking)
		ev.PID = pid
		s.Event(ev)
		h.next(t, "event")
	}
	h.quiet(t)
	killed.Store(true)
	if c := h.next(t, "event"); c.ev.Kind != wire.KindEnd || c.ev.Session != "00000000-a" {
		t.Errorf("got %+v", c.ev)
	}
	h.quiet(t)
	h.stop()
	eventually(t, "the satellite says why", func() bool { return s.Problem() != "" })
}
