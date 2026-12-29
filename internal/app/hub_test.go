package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agentdeck/internal/config"
	"agentdeck/internal/desktop"
	"agentdeck/internal/engine"
	"agentdeck/internal/hookclient"
	"agentdeck/internal/local"
	"agentdeck/internal/pad"
	"agentdeck/internal/sim"
	"agentdeck/internal/wire"
)

const (
	allowed  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	soon     = 30 * time.Second // only a failing test waits this long
	shopID   = "00000000-0000-4000-8000-000000000001"
	serverID = "00000000-0000-4000-8000-000000000002"
)

// fakeCard shows everything at once, or nothing if broken. Details longer than
// room do not fit, unless it is 0.
type fakeCard struct {
	mu      sync.Mutex
	content desktop.CardContent
	broken  bool
	room    int
	events  desktop.CardEvents
}

func (c *fakeCard) Set(content desktop.CardContent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.content = content
	if content.Tag != "" && !c.broken {
		go c.events.Shown(content.Tag)
	}
}

func (c *fakeCard) Check(content desktop.CardContent) {
	if c.room > 0 && len(content.Detail) > c.room {
		go c.events.TooLong(content.Tag)
	}
}

func (c *fakeCard) Close() {}

func (c *fakeCard) detail() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.content.Detail
}

type rig struct {
	t    *testing.T
	home string
	hub  *Hub
	card *fakeCard
	stop context.CancelFunc
	done chan error
}

// shortDir keeps the socket path within the limit of about 100 bytes.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ad")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "h")
}

func startHub(t *testing.T, finder pad.Finder, sandbox bool, change func(*HubOptions, *fakeCard)) *rig {
	t.Helper()
	r := &rig{t: t, home: shortDir(t), card: &fakeCard{}, done: make(chan error, 1)}
	o := HubOptions{
		Home: r.home, Config: config.Default(), Finder: finder, Sandbox: sandbox,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewCard: func(events desktop.CardEvents) (Card, error) {
			r.card.events = events
			return r.card, nil
		},
	}
	if change != nil {
		change(&o, r.card)
		r.home = o.Home
	}
	hub, err := NewHub(o)
	if err != nil {
		t.Fatal(err)
	}
	r.hub = hub
	ctx, cancel := context.WithCancel(context.Background())
	r.stop = cancel
	go func() { r.done <- hub.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-hub.done:
		case <-time.After(soon):
			t.Error("the hub did not stop")
		}
	})
	r.until("the companion answers", func() bool {
		_, err := local.Status(context.Background(), r.home)
		return err == nil
	})
	return r
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(soon); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	r.t.Fatalf("timed out waiting until %s", what)
}

func (r *rig) keys() string {
	var s strings.Builder
	for _, k := range r.hub.currentView().Keys {
		s.WriteByte(byte(k.State))
	}
	return s.String()
}

func (r *rig) untilKeys(want string) {
	r.t.Helper()
	r.until("the keys are "+want, func() bool { return r.keys() == want })
}

// hook runs the hook program's code and returns what it printed.
func (r *rig) hook(tool, session, event string, fields map[string]any) string {
	r.t.Helper()
	input := map[string]any{"session_id": session, "cwd": "/home/you/web-shop", "hook_event_name": event, "turn_id": "t"}
	for k, v := range fields {
		input[k] = v
	}
	b, err := json.Marshal(input)
	if err != nil {
		r.t.Error(err)
	}
	env := func(name string) string {
		if name == "AGENTDECK_HOME" {
			return r.home
		}
		return ""
	}
	var out bytes.Buffer
	hookclient.Main([]string{"-wait", "60", tool}, bytes.NewReader(b), &out, env)
	return strings.TrimSpace(out.String())
}

func (r *rig) ask(tool, session, command string) <-chan string {
	out := make(chan string, 1)
	go func() {
		out <- r.hook(tool, session, "PermissionRequest", map[string]any{
			"tool_name": "Bash", "tool_input": map[string]any{"command": command},
		})
	}()
	return out
}

func (r *rig) answer(from <-chan string) string {
	r.t.Helper()
	select {
	case s := <-from:
		return s
	case <-time.After(soon):
		r.t.Fatal("the hook did not finish")
		return ""
	}
}

func (r *rig) stillWaiting(asks ...<-chan string) {
	r.t.Helper()
	time.Sleep(150 * time.Millisecond)
	for i, a := range asks {
		select {
		case s := <-a:
			r.t.Fatalf("request %d ended early with %q", i+1, s)
		default:
		}
	}
}

func press(t *testing.T, v *sim.VirtualPad, c engine.Control) {
	t.Helper()
	if err := v.Press(c); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if err := v.Release(c); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) untilLit(v *sim.VirtualPad, key int, want engine.State) {
	r.t.Helper()
	r.until("the light changes", func() bool { return v.Snapshot().Lights[key-1].State == want })
}

// showing waits until the pad has the tag of a new request and the card has
// shown it for long enough to approve.
func (r *rig) showing(v *sim.VirtualPad, command string) {
	r.t.Helper()
	r.until("the request is on show", func() bool {
		return v.Snapshot().Tag != "" && strings.Contains(r.card.detail(), command)
	})
	time.Sleep(engine.MinShown + 100*time.Millisecond)
}

func TestApproveSettlesOnlyTheSelectedSession(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, nil)
	r.hook("claude", shopID, "SessionStart", map[string]any{"source": "startup"})
	r.untilKeys("i-----")
	r.hook("codex", serverID, "SessionStart", map[string]any{"source": "startup"})
	r.untilKeys("ii----")

	shop := r.ask("claude", shopID, "npm test")
	server := r.ask("codex", serverID, "go build")
	r.untilLit(v, 1, engine.StateAsking)
	r.untilLit(v, 2, engine.StateAsking)

	press(t, v, "c2") // nothing is selected
	r.stillWaiting(shop, server)

	press(t, v, "a2")
	r.showing(v, "go build")
	press(t, v, "c2")
	if got := r.answer(server); got != allowed {
		t.Errorf("the selected session got %q", got)
	}
	r.stillWaiting(shop)

	press(t, v, "a1")
	r.showing(v, "npm test")
	press(t, v, "c3")
	if got := r.answer(shop); !strings.Contains(got, `"behavior":"deny"`) {
		t.Errorf("declining gave %q", got)
	}
}

func TestApproveNeedsTheRequestOnShow(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, func(_ *HubOptions, c *fakeCard) { c.broken = true })
	shop := r.ask("claude", shopID, "npm test")
	r.untilLit(v, 1, engine.StateAsking)
	press(t, v, "a1")
	r.showing(v, "npm test")
	press(t, v, "c2")
	r.stillWaiting(shop)
}

func TestSimulatedPadNeverAnswersRealRequests(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), false, nil)
	r.until("the pad is connected", func() bool { return v.Snapshot().Connected })
	if got := r.answer(r.ask("claude", shopID, "npm test")); got != "" {
		t.Errorf("got %q", got)
	}
	r.untilLit(v, 1, engine.StateScreen)
}

func TestNothingToShowARequestOn(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, func(o *HubOptions, _ *fakeCard) { o.NewCard = nil })
	r.until("the pad is connected", func() bool { return v.Snapshot().Connected })
	if got := r.answer(r.ask("codex", shopID, "npm test")); got != "" {
		t.Errorf("got %q", got)
	}
	if s := r.status(); !s.Blind {
		t.Errorf("the status does not say why: %+v", s)
	}
}

func (r *rig) status() Status {
	r.t.Helper()
	raw, err := local.Status(context.Background(), r.home)
	if err != nil {
		r.t.Fatal(err)
	}
	var s Status
	if err := json.Unmarshal(raw, &s); err != nil {
		r.t.Fatal(err)
	}
	return s
}

// The agent asks on the screen at once instead of after the whole wait.
func TestRequestThatDoesNotFitGoesToTheScreen(t *testing.T) {
	long := "echo " + strings.Repeat("one more step, ", 60)
	for _, tt := range []struct {
		name         string
		screen, card bool
		command      string
		held         bool
	}{
		{"card, fits", false, true, "npm test", true},
		{"card, too long", false, true, long, false},
		{"screen, fits", true, false, "npm test", true},
		{"screen, too long", true, false, long, false},
		{"only the screen has room", true, true, "npm run test", true},
		{"neither has room", true, true, long, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := sim.New(sim.Options{Screen: tt.screen})
			r := startHub(t, v.Finder(), true, func(o *HubOptions, c *fakeCard) {
				c.room = 10
				if !tt.card {
					o.NewCard = nil
				}
			})
			r.until("the pad is connected", func() bool { return v.Snapshot().Connected })
			shop := r.ask("claude", shopID, tt.command)
			if tt.held {
				r.untilLit(v, 1, engine.StateAsking)
				r.stillWaiting(shop)
				return
			}
			if got := r.answer(shop); got != "" {
				t.Errorf("got %q", got)
			}
			r.untilLit(v, 1, engine.StateScreen)
		})
	}
}

func TestStopCommand(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, nil)
	shop := r.ask("claude", shopID, "npm test")
	r.untilLit(v, 1, engine.StateAsking)
	if err := local.Stop(context.Background(), r.home); err != nil {
		t.Fatal(err)
	}
	if got := r.answer(shop); got != "" {
		t.Errorf("stopping gave %q", got)
	}
	if err := <-r.done; err != nil {
		t.Error(err)
	}
}

func TestHeldKeyIsLetGoWhenAPromptAppears(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, func(o *HubOptions, _ *fakeCard) {
		o.Config.Controls["c5"] = engine.Gesture{WhileHeld: "key:Space"}
	})
	r.until("the pad is connected", func() bool { return v.Snapshot().Connected })
	if err := v.Press("c5"); err != nil {
		t.Fatal(err)
	}
	r.until("Space is down", func() bool { return len(v.Snapshot().Holding) == 1 })
	r.ask("claude", shopID, "npm test")
	r.until("Space is let go", func() bool { return len(v.Snapshot().Holding) == 0 })
}

func TestSessionsOfAnUnpairedComputerLeave(t *testing.T) {
	r := startHub(t, sim.New(sim.Options{}).Finder(), true, nil)
	ev := wire.Event{V: wire.Version, Tool: wire.Claude, Session: serverID, Kind: wire.KindWorking, Cwd: "/home/you/web-shop"}
	r.hub.call(func(now time.Time) {
		r.hub.carryOut(r.hub.engine.Event(now, engine.Peer{Name: "laptop"}, ev))
	})
	r.untilKeys("w-----")
	r.until("the key is free", func() bool { return r.keys() == "------" })
}

// Other computers keep their connection only while the loop works.
func TestFrozenLoopIsNoticed(t *testing.T) {
	r := startHub(t, sim.New(sim.Options{}).Finder(), true, nil)
	if !r.hub.responds() {
		t.Error("a working loop does not respond")
	}
	release := make(chan struct{})
	r.hub.call(func(time.Time) { <-release })
	if r.hub.responds() {
		t.Error("a frozen loop responds")
	}
	close(release)
	if !r.hub.responds() {
		t.Error("the loop is back but does not respond")
	}
}

func TestPadScreenCanReplaceTheCard(t *testing.T) {
	v := sim.New(sim.Options{Screen: true})
	r := startHub(t, v.Finder(), true, func(o *HubOptions, _ *fakeCard) { o.NewCard = nil })
	r.until("the pad is connected", func() bool { return v.Snapshot().Connected })
	shop := r.ask("claude", shopID, "npm test")
	r.untilLit(v, 1, engine.StateAsking)
	press(t, v, "a1")
	r.until("the screen shows it", func() bool {
		return v.Snapshot().Tag != "" && strings.Contains(strings.Join(v.Snapshot().Screen, " "), "npm test")
	})
	time.Sleep(engine.MinShown + 100*time.Millisecond)
	press(t, v, "c2")
	if got := r.answer(shop); got != allowed {
		t.Errorf("got %q", got)
	}
}

func TestUnplugReleasesAndRecovers(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, nil)
	shop := r.ask("claude", shopID, "npm test")
	r.untilLit(v, 1, engine.StateAsking)
	v.Unplug()
	if got := r.answer(shop); got != "" {
		t.Errorf("unplugging gave %q", got)
	}
	v.Plug()
	r.untilLit(v, 1, engine.StateScreen)

	r.hook("claude", shopID, "UserPromptSubmit", nil)
	r.untilLit(v, 1, engine.StateWorking)
}

func TestStoppingReleasesHeldRequests(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, nil)
	shop := r.ask("claude", shopID, "npm test")
	r.untilLit(v, 1, engine.StateAsking)
	r.stop()
	if got := r.answer(shop); got != "" {
		t.Errorf("stopping gave %q", got)
	}
}

func TestSessionsKeepTheirKeyAfterARestart(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, nil)
	r.hook("codex", shopID, "SessionStart", map[string]any{"source": "startup"})
	r.untilKeys("i-----")
	r.hook("claude", serverID, "SessionStart", map[string]any{"source": "startup"})
	r.untilKeys("ii----")
	r.hook("codex", shopID, "SessionEnd", map[string]any{"reason": "other"})
	r.untilKeys("-i----")
	r.stop()
	<-r.hub.done

	w := sim.New(sim.Options{})
	again := startHub(t, w.Finder(), true, func(o *HubOptions, _ *fakeCard) { o.Home = r.home })
	again.untilKeys("-i----")
}

func TestFilesHoldNoPrivateText(t *testing.T) {
	v := sim.New(sim.Options{})
	r := startHub(t, v.Finder(), true, nil)
	r.hook("claude", shopID, "UserPromptSubmit", map[string]any{"prompt": "secret-prompt"})
	shop := r.ask("claude", shopID, "echo secret-command")
	r.untilLit(v, 1, engine.StateAsking)
	press(t, v, "a1")
	r.showing(v, "secret-command")
	r.stop()
	r.answer(shop)
	<-r.hub.done

	files := 0
	err := filepath.WalkDir(r.home, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		for _, private := range []string{"secret", "/home/you", `\home\you`} {
			if bytes.Contains(b, []byte(private)) {
				t.Errorf("%s holds %q", filepath.Base(path), private)
			}
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Errorf("checked %d files, error %v", files, err)
	}
}
