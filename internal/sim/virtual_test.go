package sim

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/pad"
	"agentdeck/internal/wire"
)

var colors = pad.Colors{Idle: "ffffff", Working: "0050ff", Waiting: "ff8c00", Done: "00c83c", Error: "ff0000"}

// connect runs the real companion side against v. The events arrive in the
// returned channel, and everything ends with the test.
func connect(t *testing.T, v *VirtualPad) (*pad.Pad, chan pad.Event) {
	t.Helper()
	events := make(chan pad.Event, 100)
	p, err := pad.New(pad.Options{Finder: v.Finder(), Colors: colors, OnEvent: func(e pad.Event) { events <- e }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return p, events
}

func expect(t *testing.T, events chan pad.Event, want pad.Event) {
	t.Helper()
	select {
	case got := <-events:
		if in, ok := got.(pad.Input); ok {
			got = pad.Input{Input: in.Input}
		}
		if got != want {
			t.Fatalf("event = %+v, want %+v", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no event, want %+v", want)
	}
}

func moved(c engine.Control, kind engine.InputKind, steps int, tag string) pad.Event {
	return pad.Input{Input: engine.Input{Control: c, Kind: kind, Steps: steps, Tag: tag}}
}

func request(tag, detail string) engine.View {
	v := engine.View{Selected: 2, Showing: &engine.Showing{
		Session: engine.SessionInfo{Ref: engine.SessionRef{Machine: "laptop", Tool: wire.Codex}, Folder: "api-server"},
		State:   engine.StateAsking, Tag: tag, Deadline: time.Now().Add(90 * time.Second), Queued: 1,
		Request: wire.Request{ToolName: "Bash", Summary: "go test", Detail: detail, Answerable: true},
	}}
	v.Keys[0] = engine.KeyView{State: engine.StateScreen, Tool: wire.Claude}
	v.Keys[1] = engine.KeyView{State: engine.StateAsking, Tool: wire.Codex}
	return v
}

func TestVirtualPadWithTheRealCompanionSide(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := New(Options{Screen: true, Locked: true})
		p, events := connect(t, v)
		expect(t, events, pad.Connected{HasScreen: true, Locked: true, Firmware: "simulated", Simulated: true})

		p.SetView(request("7be1", "go test ./..."))
		expect(t, events, pad.Shown{Tag: "7be1"})
		s := v.Snapshot()
		if want := (Light{State: engine.StateScreen, Color: "#ff8c00"}); s.Lights[0] != want {
			t.Errorf("key 1 = %+v, want %+v", s.Lights[0], want)
		}
		if want := (Light{State: engine.StateAsking, Codex: true, Selected: true, Color: "#ff8c00"}); s.Lights[1] != want {
			t.Errorf("key 2 = %+v, want %+v", s.Lights[1], want)
		}
		if want := (Light{State: engine.StateNone}); s.Lights[2] != want {
			t.Errorf("key 3 = %+v, want %+v", s.Lights[2], want)
		}
		if !s.Connected || s.Tag != "7be1" || s.Screen[1] != "api-server" {
			t.Errorf("snapshot = %+v", s)
		}

		v.Press("c2")
		v.Press("c2") // it is down already
		expect(t, events, moved("c2", engine.Down, 0, "7be1"))
		v.Release("c2")
		expect(t, events, moved("c2", engine.Up, 0, "7be1"))
		v.Turn("kr", 3)
		expect(t, events, moved("kr", engine.Turn, 3, "7be1"))

		p.SendKeys([]byte{225, 82}, false, "")
		p.SendKeys([]byte{104}, true, "c5") // nobody holds c5
		synctest.Wait()
		v.Press("c5")
		expect(t, events, moved("c5", engine.Down, 0, "7be1"))
		p.SendKeys([]byte{104}, true, "c5")
		p.Nope(3)
		synctest.Wait()
		s = v.Snapshot()
		if want := []Typed{{"Shift+Up", false}, {"F13", true}}; !slices.Equal(s.Typed, want) {
			t.Errorf("typed = %v, want %v", s.Typed, want)
		}
		if !slices.Equal(s.Holding, []string{"F13"}) || !slices.Equal(s.Pressed, []engine.Control{"c5"}) || s.Nopes != 1 || s.NopeKey != 3 {
			t.Errorf("snapshot = %+v", s)
		}
		v.Release("c5")
		if s = v.Snapshot(); len(s.Holding) != 0 {
			t.Errorf("still holding %v", s.Holding)
		}
	})
}

func TestVirtualPadStaysConnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := New(Options{})
		p, events := connect(t, v)
		expect(t, events, pad.Connected{Firmware: "simulated", Simulated: true})
		time.Sleep(time.Minute)
		if len(events) != 0 || !p.Status().Connected || p.Status().Gaps != 0 {
			t.Errorf("after a minute: %d events, status %+v", len(events), p.Status())
		}
	})
}

func TestVirtualPadRestartAndUnplug(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := New(Options{})
		connected := pad.Connected{Firmware: "simulated", Simulated: true}
		_, events := connect(t, v)
		expect(t, events, connected)

		v.Restart()
		expect(t, events, pad.Disconnected{})
		expect(t, events, connected)

		v.Unplug()
		expect(t, events, pad.Disconnected{})
		if v.Snapshot().Connected {
			t.Error("an unplugged pad says it is connected")
		}
		v.Press("c2") // nobody hears this
		v.Release("c2")
		time.Sleep(5 * time.Second)
		if len(events) != 0 {
			t.Errorf("event %+v without a cable", <-events)
		}
		v.Plug()
		expect(t, events, connected)
	})
}

// listenTo opens the pad without a companion and returns its messages.
func listenTo(t *testing.T, v *VirtualPad) (pad.Port, chan map[string]any) {
	t.Helper()
	ports, err := v.Finder()(t.Context())
	if err != nil || len(ports) != 1 {
		t.Fatalf("find = %v, %v", ports, err)
	}
	got := make(chan map[string]any, 1000)
	go func() {
		defer close(got)
		lines := bufio.NewScanner(ports[0])
		for lines.Scan() {
			var m map[string]any
			if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
				t.Errorf("unreadable message %q", lines.Text())
			}
			got <- m
		}
	}()
	return ports[0], got
}

func TestVirtualPadGoesDarkWithoutACompanion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := New(Options{})
		port, got := listenTo(t, v)
		for range 3 {
			began := time.Now()
			if m := <-got; m["t"] != "hello" || m["p"] != 1.0 || m["boot"] == "" {
				t.Fatalf("message = %v, want a hello", m)
			}
			if wait := time.Since(began); wait > time.Second {
				t.Errorf("%v until the next hello", wait)
			}
		}
		if again, _ := v.Finder()(t.Context()); again != nil {
			t.Error("the port was opened twice")
		}

		io.WriteString(port, `{"t":"st","n":"4c1d","k":"iiiiii","m":"cccccc","sel":1,"r":""}`+"\n")
		if s := v.Snapshot(); s.Connected || s.Lights[0].State != engine.StateNone {
			t.Errorf("it obeyed before the welcome: %+v", s)
		}
		io.WriteString(port, `{"t":"welcome","p":1,"n":"4c1d"}`+"\n"+`{"t":"st","n":"4c1d","k":"iiiiii",`)
		io.WriteString(port, `"m":"cccccc","sel":1,"r":"7be1"}`+"\n"+`{"t":"st","n":"0000","k":"------","m":"------","sel":0,"r":""}`+"\n")
		if m := <-got; m["t"] != "hb" || m["n"] != "4c1d" {
			t.Errorf("message = %v, want a heartbeat", m)
		}
		if s := v.Snapshot(); !s.Connected || !s.Lights[0].Selected || s.Tag != "7be1" {
			t.Errorf("snapshot = %+v", s)
		}

		v.Press("c5")
		io.WriteString(port, `{"t":"key","n":"4c1d","e":"hold","k":[104],"c":"c5"}`+"\n")
		time.Sleep(silenceLimit + time.Millisecond)
		if s := v.Snapshot(); s.Connected || s.Lights[0].State != engine.StateNone || len(s.Holding) != 0 {
			t.Errorf("after 3 s of silence: %+v", s)
		}

		port.Close()
		if _, err := port.Write([]byte("x")); err == nil {
			t.Error("a closed port took a message")
		}
		for range got {
		}
	})
}

func TestVirtualPadReportsAge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		v := New(Options{})
		ports, _ := v.Finder()(t.Context())
		read := func() map[string]any {
			buf := make([]byte, maxLine)
			n, err := ports[0].Read(buf)
			var m map[string]any
			if err != nil || json.Unmarshal(buf[:n], &m) != nil {
				t.Fatalf("read %q, %v", buf[:n], err)
			}
			return m
		}
		read()
		io.WriteString(ports[0], `{"t":"welcome","p":1,"n":"4c1d"}`+"\n"+`{"t":"st","n":"4c1d","k":"a-----","m":"c-----","sel":1,"r":"7be1"}`+"\n")
		read()
		v.Press("c2")
		time.Sleep(250 * time.Millisecond) // the companion is slow to read
		want := map[string]any{"t": "in", "n": "4c1d", "s": 1.0, "c": "c2", "e": "down", "r": "7be1", "age": 250.0}
		if got := read(); !reflect.DeepEqual(got, want) {
			t.Errorf("message = %v, want %v", got, want)
		}
	})
}

func TestVirtualPadRefusesUnknownControls(t *testing.T) {
	v := New(Options{})
	for name, err := range map[string]error{
		"press":      v.Press("c9"),
		"press turn": v.Press("kl"),
		"release":    v.Release(""),
		"turn key":   v.Turn("c1", 1),
		"no steps":   v.Turn("kl", 0),
		"many steps": v.Turn("kl", 101),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestChord(t *testing.T) {
	for want, codes := range map[string][]int{
		"Shift+Up": {225, 82}, "Ctrl+Alt+K": {224, 226, 14}, "F13": {104}, "F24": {115}, "F1": {58}, "F12": {69},
		"0": {39}, "1": {30}, "9": {38}, "A": {4}, "Z": {29}, "Enter": {40}, "Win+Equal": {227, 46}, "key 200": {200},
	} {
		if got := chord(codes); got != want {
			t.Errorf("chord(%v) = %q, want %q", codes, got, want)
		}
	}
}
