package pad

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"agentdeck/internal/engine"
)

func TestConnectAfterConsoleNoise(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		r.pad.SetView(asking("7be1", "Bash", "ls", time.Now().Add(time.Minute)))

		d.raw("\x1b]0;code.py | 11.0.1\x1b\\\r\nAuto-reload is on.\r\n>>> \r\n{\"t\":\"hello\"\n[1,2]\nnull\n")
		d.say(`{"t":"hello","p":1}`) // no boot id
		d.say(`{"t":"hb","n":"4c1d"}`)
		synctest.Wait()
		if n := d.port.wrote.Load(); n != 0 {
			t.Fatalf("wrote %d bytes before a valid hello", n)
		}

		d.say(`{"t":"hello","p":1,"boot":"9f3a01c2","fw":"0.1.0","screen":0,"locked":1,"new":{"a":[1]}}`)
		welcome := <-d.got
		palette := <-d.got
		state := <-d.got
		n, _ := welcome["n"].(string)
		if welcome["t"] != "welcome" || welcome["p"] != 1.0 || len(n) != 4 {
			t.Errorf("welcome = %v", welcome)
		}
		if want := (map[string]any{"t": "pal", "n": n, "i": "ffffff", "w": "0050ff", "a": "ff8c00", "d": "00c83c", "e": "ff0000"}); !reflect.DeepEqual(palette, want) {
			t.Errorf("palette = %v, want %v", palette, want)
		}
		if want := (map[string]any{"t": "st", "n": n, "k": "iwa---", "m": "cxc---", "sel": 3.0, "r": "7be1"}); !reflect.DeepEqual(state, want) {
			t.Errorf("state = %v, want %v", state, want)
		}
		if got := r.take(); len(got) != 0 {
			t.Errorf("events before the pad answered: %v", got)
		}

		d.say(`{"t":"hb","n":%q}`, n)
		if got, want := r.take(), []Event{Connected{Locked: true, Firmware: "0.1.0"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
		if s := r.pad.Status(); !s.Connected || s.Port != "COM7" || !s.Locked || s.Problem != "" {
			t.Errorf("status = %+v", s)
		}

		r.finish()
		if d.next("bye")["n"] != n {
			t.Error("bye carries the wrong nonce")
		}
		if got, want := r.take(), []Event{Disconnected{}}; !reflect.DeepEqual(got, want) {
			t.Errorf("events at the end = %v, want %v", got, want)
		}
	})
}

func TestSplitMergedAndLongLines(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		n := d.join("9f3a01c2")
		r.take()

		line := func(seq int, control string) string {
			return fmt.Sprintf(`{"t":"in","n":%q,"s":%d,"c":%q,"e":"down","r":"","age":0}`, n, seq, control)
		}
		for _, b := range line(1, "a1") + "\r\n" {
			d.raw(string(b))
		}
		d.raw(line(2, "a2") + "\n" + line(3, "a3") + "\n" + line(4, "a4")[:20])
		d.raw(line(4, "a4")[20:] + "\n")
		if got, want := r.inputs(), "a1-down a2-down a3-down a4-down "; got != want {
			t.Errorf("inputs = %q, want %q", got, want)
		}

		// The end of a line that is too long is a valid message by itself.
		d.raw(strings.Repeat("x", maxLine) + line(5, "c2") + "\n")
		d.raw(strings.Repeat(" ", 5000) + "\n")
		if got := r.inputs(); got != "" {
			t.Errorf("a line that is too long was used: %q", got)
		}
		padded := line(5, "a5")
		d.raw(strings.Repeat(" ", maxLine-1-len(padded)) + padded + "\n")
		if got, want := r.inputs(), "a5-down "; got != want {
			t.Errorf("inputs = %q, want %q", got, want)
		}
		r.finish()
	})
}

func TestDropsWhatDoesNotBelong(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		n := d.join("9f3a01c2")
		r.take()

		steps := []struct {
			name string
			send func()
			want string
			gaps int
		}{
			{"first may start anywhere", func() { d.input(n, 17, "c2", "down") }, "c2-down ", 0},
			{"next", func() { d.input(n, 18, "c2", "up") }, "c2-up ", 0},
			{"repeated", func() { d.input(n, 18, "c2", "down") }, "", 0},
			{"backwards", func() { d.input(n, 3, "c2", "down") }, "", 0},
			{"other nonce", func() { d.input("zzzz", 19, "c2", "down") }, "", 0},
			{"no nonce", func() { d.say(`{"t":"in","s":19,"c":"c2","e":"down","age":0}`) }, "", 0},
			{"no number", func() { d.say(`{"t":"in","n":%q,"c":"c2","e":"down","age":0}`, n) }, "", 0},
			{"still in order", func() { d.input(n, 19, "c2", "down") }, "c2-down ", 0},
			{"after a gap", func() { d.input(n, 21, "c2", "down") }, "lost ", 1},
			{"in order again", func() { d.input(n, 22, "c2", "up") }, "c2-up ", 1},
			{"unknown control", func() { d.input(n, 23, "zz", "down") }, "", 1},
			{"unknown event", func() { d.input(n, 24, "c2", "squeeze") }, "", 1},
			{"a turn that is no turn", func() { d.input(n, 25, "c2", "turn") }, "", 1},
			{"no age", func() { d.say(`{"t":"in","n":%q,"s":26,"c":"c2","e":"down","r":"7be1"}`, n) }, "", 1},
			{"negative age", func() { d.say(`{"t":"in","n":%q,"s":27,"c":"c2","e":"down","r":"7be1","age":-5}`, n) }, "", 1},
			{"unknown type", func() { d.say(`{"t":"news","n":%q,"s":1}`, n) }, "", 1},
			{"turn", func() { d.say(`{"t":"in","n":%q,"s":28,"c":"kr","e":"turn","d":2,"age":1}`, n) }, "kr-turn ", 1},
		}
		for _, s := range steps {
			s.send()
			if got := r.inputs(); got != s.want {
				t.Errorf("%s: inputs = %q, want %q", s.name, got, s.want)
			}
			if got := r.pad.Status().Gaps; got != s.gaps {
				t.Errorf("%s: gaps = %d, want %d", s.name, got, s.gaps)
			}
		}
		r.finish()
	})
}

func TestInputCarriesTagStepsAndAge(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		n := d.join("9f3a01c2")
		r.take()
		d.say(`{"t":"in","n":%q,"s":1,"c":"kl","e":"turn","d":4,"r":"7be1","age":420}`, n)
		want := []Event{Input{
			Input: engine.Input{Control: "kl", Kind: engine.Turn, Steps: 4, Tag: "7be1", Age: 420 * time.Millisecond},
			At:    time.Now(),
		}}
		if got := r.take(); !reflect.DeepEqual(got, want) {
			t.Errorf("events = %+v, want %+v", got, want)
		}
		r.finish()
	})
}

func TestSilentPadIsLostAndFoundAgain(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		first, second := newDevice(t, "COM7").listen(), newDevice(t, "COM7").listen()
		r := start(t, []*device{first}, []*device{second})
		n := first.join("9f3a01c2")
		for range 5 {
			time.Sleep(time.Second)
			first.say(`{"t":"hb","n":%q}`, n)
		}
		if got := r.take(); len(got) != 1 {
			t.Fatalf("events while alive = %v, want one Connected", got)
		}

		// Messages that do not belong here do not count as a sign of life.
		time.Sleep(2 * time.Second)
		first.say(`{"t":"hb","n":"zzzz"}`)
		time.Sleep(900 * time.Millisecond)
		if got := r.take(); len(got) != 0 {
			t.Fatalf("lost after less than 3 s: %v", got)
		}
		time.Sleep(400 * time.Millisecond)
		if got, want := r.take(), []Event{Disconnected{}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("events after 3 s of silence = %v, want %v", got, want)
		}
		if s := r.pad.Status(); s.Connected || !strings.Contains(s.Problem, "stopped answering") {
			t.Errorf("status = %+v", s)
		}

		other := second.join("77aa01c2")
		if other == n {
			t.Error("the nonce was used again")
		}
		if got := r.take(); len(got) != 1 {
			t.Errorf("events after it came back = %v, want one Connected", got)
		}
		r.finish()
	})
}

func TestLineAfterLongSilenceIsNotUsed(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		p, err := New(Options{Colors: testColors, Finder: SerialFinder(), OnEvent: func(e Event) { t.Errorf("event %v", e) }})
		if err != nil {
			t.Fatal(err)
		}
		d := newDevice(t, "COM7")
		c := newConn(d.port)
		l := newLink(p, c, hello{boot: "9f3a01c2"}, "")
		c.lines <- line{[]byte(`{"t":"in","n":"` + l.nonce + `","s":1,"c":"c2","e":"down","r":"7be1","age":3}`), l.heard.Add(silenceLimit + 1)}
		if _, err := l.run(t.Context()); err != errSilent {
			t.Errorf("run = %v, want %v", err, errSilent)
		}
		c.close()
	})
}

func TestPadRestartsWhileConnected(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		d.hello("9f3a01c2")
		n := d.next("welcome")["n"].(string)
		d.hello("9f3a01c2") // sent before the pad read the welcome
		d.say(`{"t":"hb","n":%q}`, n)
		d.input(n, 1, "c3", "down")
		if got, want := len(r.take()), 2; got != want {
			t.Fatalf("%d events, want Connected and Input", got)
		}

		d.hello("77aa01c2")
		if got, want := r.take(), []Event{Disconnected{}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("events after the restart = %v, want %v", got, want)
		}
		again := d.next("welcome")["n"].(string)
		if again == n {
			t.Error("the nonce was used again")
		}
		d.input(n, 2, "c2", "down") // left over from before the restart
		if got := r.take(); len(got) != 0 {
			t.Errorf("an old message was used: %v", got)
		}
		d.say(`{"t":"hb","n":%q}`, again)
		d.input(again, 1, "c2", "down")
		if got := r.take(); len(got) != 2 {
			t.Errorf("events after it came back = %v, want Connected and Input", got)
		}

		// The same start again after a while: the pad gave up on us.
		time.Sleep(helloLeftover)
		d.hello("77aa01c2")
		if got, want := r.take(), []Event{Disconnected{}}; !reflect.DeepEqual(got, want) {
			t.Errorf("events after a late hello = %v, want %v", got, want)
		}
		r.finish()
	})
}

func TestPadThatNeverAnswersIsNotReported(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		d.hello("9f3a01c2")
		time.Sleep(4 * time.Second)
		if got := r.take(); len(got) != 0 {
			t.Errorf("events = %v, want none", got)
		}
		r.finish()
	})
}

func TestUnplugDuringWrite(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7") // never reads
		r := start(t, []*device{d})
		d.hello("9f3a01c2")
		synctest.Wait()
		if r.pad.link.conn.out.stuck(time.Now().Add(time.Second)) == 0 {
			t.Fatal("no write is in progress")
		}
		d.conn.Close()
		synctest.Wait()
		if s := r.pad.Status(); !strings.Contains(s.Problem, "unplugged") {
			t.Errorf("status = %+v", s)
		}
		r.finish()
	})
}

func TestPadThatStopsReading(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7")
		r := start(t, []*device{d})
		d.hello("9f3a01c2")
		synctest.Wait()
		r.pad.mu.Lock()
		n := r.pad.link.nonce
		r.pad.mu.Unlock()
		d.say(`{"t":"hb","n":%q}`, n)
		began := time.Now()
		for i := range 1000 { // none of this may block
			v := engine.View{Selected: i % 7}
			r.pad.SetView(v)
			r.pad.SendKeys([]byte{225, 82}, false, "")
			r.pad.Nope(0)
		}
		if waited := time.Since(began); waited != 0 {
			t.Errorf("the caller waited %v", waited)
		}
		time.Sleep(time.Second)
		d.say(`{"t":"hb","n":%q}`, n)
		time.Sleep(writeLimit)
		if got, want := r.take(), []Event{Connected{Firmware: "0.1.0"}, Disconnected{}}; !reflect.DeepEqual(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
		if s := r.pad.Status(); !strings.Contains(s.Problem, "stopped listening") {
			t.Errorf("status = %+v", s)
		}
		r.finish()
	})
}

func TestSeveralPorts(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		console, silent, right := newDevice(t, "COM5").listen(), newDevice(t, "COM6").listen(), newDevice(t, "COM7").listen()
		r := start(t, []*device{console, silent, right})
		console.raw("Adafruit CircuitPython 11.0.1\r\n>>> ")
		time.Sleep(2 * time.Second)
		right.join("9f3a01c2")
		if got := r.take(); len(got) != 1 {
			t.Fatalf("events = %v, want one Connected", got)
		}
		if got := r.pad.Status().Port; got != "COM7" {
			t.Errorf("port = %s, want COM7", got)
		}
		for _, d := range []*device{console, silent} {
			if _, open := <-d.got; open || d.port.wrote.Load() != 0 {
				t.Errorf("%s: %d bytes were written to it", d.port.name, d.port.wrote.Load())
			}
		}
		r.finish()
	})
}

func TestNoHello(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		quiet, other := newDevice(t, "COM5").listen(), newDevice(t, "COM6").listen()
		r := start(t, []*device{quiet}, []*device{other})
		time.Sleep(helloWait - time.Millisecond)
		select {
		case <-quiet.got:
			t.Fatal("the port was closed too early")
		default:
		}
		time.Sleep(2 * time.Millisecond)
		if _, open := <-quiet.got; open {
			t.Error("something was written to a silent port")
		}
		if s := r.pad.Status(); !strings.Contains(s.Problem, "firmware") {
			t.Errorf("status = %+v", s)
		}

		time.Sleep(rescanEvery)
		other.say(`{"t":"hello","p":2,"boot":"9f3a01c2","fw":"9.0.0"}`)
		if _, open := <-other.got; open {
			t.Error("something was written to a pad with another protocol")
		}
		synctest.Wait()
		if s := r.pad.Status(); !strings.Contains(s.Problem, "same version") {
			t.Errorf("status = %+v", s)
		}
		time.Sleep(rescanEvery)
		synctest.Wait()
		if s := r.pad.Status(); !strings.HasPrefix(s.Problem, "No pad found.") {
			t.Errorf("status = %+v", s)
		}
		r.finish()
	})
}

func TestStateIsRepeatedAndNewestWins(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		n := d.join("9f3a01c2")
		d.next("st")
		last := time.Now()
		for range 10 {
			d.next("st")
			if wait := time.Since(last); wait > time.Second {
				t.Errorf("%v between two states", wait)
			}
			last = time.Now()
			d.say(`{"t":"hb","n":%q}`, n)
		}
		r.pad.SetView(engine.View{Selected: 2})
		synctest.Wait()
		if m := d.next("st"); m["sel"] != 2.0 || time.Since(last) != 0 {
			t.Errorf("state after %v = %v", time.Since(last), m)
		}
		r.pad.SetView(engine.View{Selected: 2})
		synctest.Wait()
		if len(d.got) != 0 {
			t.Errorf("an equal view was sent again: %v", <-d.got)
		}
		r.finish()
	})
}

func TestKeysAndNope(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		r.pad.SendKeys([]byte{40}, false, "") // no pad yet, so never typed
		n := d.join("9f3a01c2")
		r.take()
		r.pad.SendKeys(nil, false, "")
		r.pad.SendKeys([]byte{225, 82}, false, "c1")
		r.pad.SendKeys([]byte{104}, true, "c5")
		r.pad.ReleaseKeys("c5")
		r.pad.Nope(7)
		r.pad.Nope(3)
		for _, want := range []map[string]any{
			{"t": "key", "n": n, "e": "tap", "k": []any{225.0, 82.0}},
			{"t": "key", "n": n, "e": "hold", "k": []any{104.0}, "c": "c5"},
			{"t": "key", "n": n, "e": "release", "c": "c5"},
		} {
			if got := d.next("key"); !reflect.DeepEqual(got, want) {
				t.Errorf("key message = %v, want %v", got, want)
			}
		}
		if got := d.next("nope"); got["k"] != 3.0 {
			t.Errorf("nope = %v", got)
		}
		r.finish()
	})
}

func TestPadScreen(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "COM7").listen()
		r := start(t, []*device{d})
		r.pad.SetView(asking("7be1", "Bash", "go test ./...", time.Now().Add(45*time.Second)))
		d.say(`{"t":"hello","p":1,"boot":"9f3a01c2","fw":"0.1.0","screen":1,"locked":0}`)
		n := d.next("welcome")["n"].(string)
		for i := range screenRows {
			if m := d.next("txt"); m["l"] != float64(i) {
				t.Fatalf("row %d = %v", i, m)
			}
		}
		if m := d.next("show"); m["r"] != "7be1" {
			t.Errorf("show = %v", m)
		}
		d.say(`{"t":"shown","n":%q,"r":"0000"}`, n) // not the one on the screen
		d.say(`{"t":"shown","n":%q,"r":"7be1"}`, n)
		if got, want := r.take(), []Event{Connected{HasScreen: true, Firmware: "0.1.0"}, Shown{"7be1"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}

		r.pad.SetView(asking("8cf2", "Bash", strings.Repeat("rm -rf build ; ", 30), time.Now().Add(45*time.Second)))
		if m := d.next("st"); m["r"] != "8cf2" {
			t.Errorf("state = %v", m)
		}
		if m := d.next("show"); m["r"] != "" {
			t.Errorf("a request that was cut off is shown as %v", m)
		}
		d.say(`{"t":"shown","n":%q,"r":"8cf2"}`, n)
		d.say(`{"t":"shown","n":%q,"r":"7be1"}`, n)
		d.say(`{"t":"shown","n":%q,"r":""}`, n)
		if got := r.take(); len(got) != 0 {
			t.Errorf("events for a request that was cut off = %v", got)
		}
		r.finish()
	})
}

type simulatedPort struct{ Port }

func (simulatedPort) Simulated() bool { return true }

func TestSimulatedPortIsReported(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		d := newDevice(t, "virtual").listen()
		events := make(chan Event, 10)
		p, err := New(Options{Colors: testColors, OnEvent: func(e Event) { events <- e },
			Finder: func(context.Context) ([]Port, error) { return []Port{simulatedPort{d.port}}, nil }})
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})
		go func() { p.Run(ctx); close(ended) }()
		d.join("9f3a01c2")
		if got := <-events; got != (Connected{Firmware: "0.1.0", Simulated: true}) {
			t.Errorf("event = %+v", got)
		}
		stop()
		<-ended
	})
}

func TestNewRefusesBadOptions(t *testing.T) {
	finder := func(context.Context) ([]Port, error) { return nil, nil }
	onEvent := func(Event) {}
	bad := testColors
	bad.Working = "blue"
	for name, o := range map[string]Options{
		"no finder": {Colors: testColors, OnEvent: onEvent},
		"no events": {Colors: testColors, Finder: finder},
		"bad color": {Colors: bad, Finder: finder, OnEvent: onEvent},
		"no colors": {Finder: finder, OnEvent: onEvent},
	} {
		if _, err := New(o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
