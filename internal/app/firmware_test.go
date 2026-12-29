package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/pad"
)

// deskPad is the pad's real firmware, running on desktop Python.
type deskPad struct {
	in     io.WriteCloser
	toHub  *io.PipeReader
	lights chan deskState
	mu     sync.Mutex
	found  bool
}

type deskState struct {
	Lights []string `json:"lights"`
	Held   []int    `json:"held"`
	Typed  [][]int  `json:"typed"`
}

// findPython runs each candidate, because python3 on Windows can be a
// placeholder that only points to the Microsoft Store.
func findPython() string {
	for _, name := range []string{"python3", "python"} {
		if exec.Command(name, "-c", "").Run() == nil {
			return name
		}
	}
	return ""
}

func startDeskPad(t *testing.T) *deskPad {
	t.Helper()
	python := findPython()
	if python == "" {
		t.Skip("needs Python to run the firmware")
	}
	cmd := exec.Command(python, filepath.Join("..", "..", "firmware", "tests", "desk_pad.py"))
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r, w := io.Pipe()
	d := &deskPad{in: in, toHub: r, lights: make(chan deskState, 1)}
	copied, ready := make(chan struct{}), make(chan struct{})
	begin := sync.OnceFunc(func() { close(ready) })
	go func() {
		defer close(copied)
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			begin()
			if text, ok := strings.CutPrefix(lines.Text(), "!lights "); ok {
				var s deskState
				if json.Unmarshal([]byte(text), &s) == nil {
					d.lights <- s
				}
				continue
			}
			w.Write(append(lines.Bytes(), '\n'))
		}
		w.CloseWithError(io.EOF)
	}()
	t.Cleanup(func() {
		in.Close()
		r.Close()
		<-copied
		cmd.Wait()
	})
	// The companion gives up on a port that stays silent, and Python can take
	// a while to start.
	select {
	case <-ready:
	case <-copied:
		t.Fatal("the firmware stopped at once")
	case <-time.After(soon):
		t.Fatal("the firmware did not start")
	}
	return d
}

func (d *deskPad) Name() string               { return "firmware on a desk" }
func (d *deskPad) Simulated() bool            { return true }
func (d *deskPad) Read(p []byte) (int, error) { return d.toHub.Read(p) }
func (d *deskPad) Close() error               { return nil }

func (d *deskPad) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.in.Write(p)
}

func (d *deskPad) find(context.Context) ([]pad.Port, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.found {
		return nil, errors.New("already in use")
	}
	d.found = true
	return []pad.Port{d}, nil
}

func (d *deskPad) do(command string) { d.Write([]byte("!" + command + "\n")) }

func (d *deskPad) state(t *testing.T) deskState {
	t.Helper()
	d.do("lights")
	select {
	case s := <-d.lights:
		return s
	case <-time.After(soon):
		t.Fatal("the firmware did not answer")
		return deskState{}
	}
}

func (d *deskPad) press(control string) {
	d.do("down " + control)
	time.Sleep(80 * time.Millisecond)
	d.do("up " + control)
}

// isAmber allows for dimming and the pulse of a selected key.
func isAmber(rrggbb string) bool {
	var c [3]int
	for i := range c {
		for _, digit := range rrggbb[2*i : 2*i+2] {
			c[i] = c[i]*16 + strings.IndexRune("0123456789abcdef", digit)
		}
	}
	return c[0] > c[1] && c[1] > c[2]
}

func TestRealFirmwareApproves(t *testing.T) {
	d := startDeskPad(t)
	r := startHub(t, d.find, true, nil)
	r.until("the firmware is connected", func() bool { return r.hub.pad.Status().Connected })

	r.hook("claude", shopID, "SessionStart", map[string]any{"source": "startup"})
	r.untilKeys("i-----")
	r.hook("claude", serverID, "UserPromptSubmit", nil)
	r.untilKeys("iw----")
	shop := r.ask("claude", shopID, "npm test")
	r.untilKeys("aw----")
	r.until("key 1 is amber", func() bool { return isAmber(d.state(t).Lights[0]) })
	if s := d.state(t); isAmber(s.Lights[1]) || s.Lights[5] != "000000" {
		t.Errorf("the other lights are wrong: %v", s.Lights)
	}

	d.press("c2") // nothing is selected yet
	r.stillWaiting(shop)
	d.press("a1")
	r.until("session 1 is selected and shown", func() bool {
		return r.hub.currentView().Selected == 1 && strings.Contains(r.card.detail(), "npm test")
	})
	time.Sleep(engine.MinShown + 200*time.Millisecond)
	d.press("c2")
	if got := r.answer(shop); got != allowed {
		t.Errorf("got %q", got)
	}
}

func TestRealFirmwareTypesAndLetsGo(t *testing.T) {
	d := startDeskPad(t)
	r := startHub(t, d.find, true, nil)
	r.until("the firmware is connected", func() bool { return r.hub.pad.Status().Connected })

	const f13 = 0x68
	d.do("down c5")
	r.until("the talk key is held", func() bool { h := d.state(t).Held; return len(h) == 1 && h[0] == f13 })
	d.do("up c5")
	r.until("the talk key is released", func() bool { return len(d.state(t).Held) == 0 })

	d.do("turn 1")
	r.until("the knob typed PageDown", func() bool {
		typed := d.state(t).Typed
		return len(typed) > 0 && len(typed[len(typed)-1]) == 1 && typed[len(typed)-1][0] == 0x4e
	})
}

func TestRealFirmwareLetsGoForAPrompt(t *testing.T) {
	d := startDeskPad(t)
	r := startHub(t, d.find, true, func(o *HubOptions, _ *fakeCard) {
		o.Config.Controls["c5"] = engine.Gesture{WhileHeld: "key:Space"}
	})
	r.until("the firmware is connected", func() bool { return r.hub.pad.Status().Connected })
	d.do("down c5")
	r.until("Space is held", func() bool { return len(d.state(t).Held) == 1 })
	r.ask("claude", shopID, "npm test")
	r.until("Space is let go", func() bool { return len(d.state(t).Held) == 0 })
	d.do("up c5")
}
