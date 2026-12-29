// Package sim is a pad without hardware: a VirtualPad that speaks the pad's
// side of the protocol in docs/design.md, and a web page to look at it and
// press its keys.
//
// It reports itself as simulated, so it must never be used to answer requests
// from real sessions.
package sim

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/pad"
)

const (
	aliveEvery   = time.Second
	silenceLimit = 3 * time.Second
	maxLine      = 200
	screenRows   = 12
	keepTyped    = 8
)

// Controls lists every control that can be pressed.
var Controls = []engine.Control{
	"a1", "a2", "a3", "a4", "a5", "a6",
	"c1", "c2", "c3", "c4", "c5", "c6",
	"kp", "jp", "ju", "jd", "jl", "jr",
}

// Options describe the pad to simulate.
type Options struct {
	Screen bool // it has the optional screen
	Locked bool
}

// VirtualPad is a pad.Port with a pad behind it. All methods may be called from
// any goroutine.
type VirtualPad struct {
	opts    Options
	changed chan struct{} // wakes Read

	mu      sync.Mutex
	plugged bool
	open    bool
	out     []byte // waiting to be read by the companion
	in      []byte // an unfinished line from the companion
	boot    string
	aliveAt time.Time // when the next hello or heartbeat is due

	nonce   string // empty while not connected
	heard   time.Time
	seq     int
	inputs  []input
	pressed map[engine.Control]bool

	colors  map[byte]string
	keys    string
	tools   string
	sel     int
	tag     string
	lines   [screenRows]string
	screen  []string
	held    map[engine.Control]string
	typed   []Typed
	nopes   int
	nopeKey int
}

type input struct {
	control engine.Control
	event   engine.InputKind
	steps   int
	tag     string
	at      time.Time
}

// Typed is a key combination the pad would have typed.
type Typed struct {
	Keys string `json:"keys"`
	Held bool   `json:"held"` // kept down until the control was released
}

// Light is what one agent key shows.
type Light struct {
	State    engine.State
	Codex    bool
	Selected bool
	Color    string // "#rrggbb", or empty when the light is off
}

// Snapshot is everything there is to see on the pad. Only Screen can be nil.
type Snapshot struct {
	Connected bool
	Lights    [engine.Keys]Light
	Tag       string           // the request tag a press would carry
	Screen    []string         // nil without a screen
	Pressed   []engine.Control // sorted
	Holding   []string         // key combinations kept down, sorted
	Typed     []Typed          // the last few, oldest first
	Nopes     int              // how often the pad was told that a press did nothing
	NopeKey   int              // 1 to 6, or 0 for all keys
}

// New returns a pad that is plugged in.
func New(o Options) *VirtualPad {
	return &VirtualPad{
		opts:    o,
		changed: make(chan struct{}, 1),
		plugged: true,
		boot:    newBoot(),
		pressed: map[engine.Control]bool{},
		held:    map[engine.Control]string{},
	}
}

func newBoot() string {
	var b [4]byte
	rand.Read(b[:]) // never fails, it would end the program instead
	return hex.EncodeToString(b[:])
}

// Finder returns a pad.Finder that finds only this pad.
func (v *VirtualPad) Finder() pad.Finder {
	return func(context.Context) ([]pad.Port, error) {
		v.mu.Lock()
		defer v.mu.Unlock()
		if !v.plugged || v.open {
			return nil, nil
		}
		v.open = true
		v.out, v.in, v.aliveAt = nil, nil, time.Time{}
		return []pad.Port{v}, nil
	}
}

// Name is part of pad.Port.
func (v *VirtualPad) Name() string { return "simulated pad" }

// Simulated tells the companion that no real pad is behind this port.
func (v *VirtualPad) Simulated() bool { return true }

// Read returns what the pad sends, and waits until there is something.
func (v *VirtualPad) Read(p []byte) (int, error) {
	for {
		v.mu.Lock()
		if !v.open {
			v.mu.Unlock()
			return 0, io.EOF
		}
		now := time.Now()
		v.speak(now)
		if len(v.out) > 0 {
			n := copy(p, v.out)
			v.out = v.out[n:]
			v.mu.Unlock()
			return n, nil
		}
		wait := v.aliveAt.Sub(now)
		v.mu.Unlock()

		select {
		case <-v.changed:
		case <-time.After(wait):
		}
	}
}

// speak queues the inputs since the last call and the regular sign of life.
func (v *VirtualPad) speak(now time.Time) {
	v.checkSilence(now)
	for _, in := range v.inputs {
		v.seq++
		m := map[string]any{
			"t": "in", "n": v.nonce, "s": v.seq, "c": in.control, "e": in.event,
			"r": in.tag, "age": now.Sub(in.at).Milliseconds(),
		}
		if in.event == engine.Turn {
			m["d"] = in.steps
		}
		v.send(m)
	}
	v.inputs = nil
	if now.Before(v.aliveAt) {
		return
	}
	v.aliveAt = now.Add(aliveEvery)
	if v.nonce != "" {
		v.send(map[string]any{"t": "hb", "n": v.nonce})
		return
	}
	v.send(map[string]any{
		"t": "hello", "p": 1, "boot": v.boot, "fw": "simulated",
		"screen": number(v.opts.Screen), "locked": number(v.opts.Locked),
	})
}

func number(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (v *VirtualPad) send(m map[string]any) {
	line, err := json.Marshal(m)
	if err != nil || len(line)+1 > maxLine {
		return
	}
	v.out = append(append(v.out, line...), '\n')
}

// Write takes what the companion sends.
func (v *VirtualPad) Write(p []byte) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.open {
		return 0, io.ErrClosedPipe
	}
	v.in = append(v.in, p...)
	for {
		line, rest, found := bytes.Cut(v.in, []byte("\n"))
		if !found {
			break
		}
		v.in = rest
		if len(line)+1 <= maxLine {
			v.hear(line, time.Now())
		}
	}
	v.wake()
	return len(p), nil
}

// Close is the companion letting go of the port.
func (v *VirtualPad) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.open = false
	v.wake()
	return nil
}

func (v *VirtualPad) wake() {
	select {
	case v.changed <- struct{}{}:
	default:
	}
}

type order struct {
	T string `json:"t"`
	N string `json:"n"`
	P int    `json:"p"`

	K   json.RawMessage `json:"k"` // text, a number or a list, depending on t
	M   string          `json:"m"`
	Sel int             `json:"sel"`
	R   string          `json:"r"`
	E   string          `json:"e"`
	C   engine.Control  `json:"c"`
	L   int             `json:"l"`
	X   string          `json:"x"`

	Idle    string `json:"i"`
	Working string `json:"w"`
	Waiting string `json:"a"`
	Done    string `json:"d"`
}

func (v *VirtualPad) hear(line []byte, now time.Time) {
	var o order
	if json.Unmarshal(line, &o) != nil {
		return
	}
	if o.T == "welcome" && o.P == 1 && o.N != "" {
		v.disconnect()
		v.nonce, v.heard, v.aliveAt = o.N, now, now
		return
	}
	if v.nonce == "" || o.N != v.nonce {
		return
	}
	v.heard = now
	switch o.T {
	case "pal":
		v.colors = map[byte]string{
			byte(engine.StateIdle): o.Idle, byte(engine.StateWorking): o.Working,
			byte(engine.StateAsking): o.Waiting, byte(engine.StateScreen): o.Waiting,
			byte(engine.StateDone): o.Done, byte(engine.StateError): o.E,
		}
	case "st":
		var keys string
		if json.Unmarshal(o.K, &keys) == nil && len(keys) == engine.Keys && len(o.M) == engine.Keys {
			v.keys, v.tools, v.sel, v.tag = keys, o.M, o.Sel, o.R
		}
	case "key":
		if o.E == "release" {
			delete(v.held, o.C)
			return
		}
		var codes []int
		if json.Unmarshal(o.K, &codes) == nil {
			v.typeKeys(chord(codes), o)
		}
	case "txt":
		if o.L >= 0 && o.L < screenRows {
			v.lines[o.L] = o.X
		}
	case "show":
		if v.opts.Screen {
			v.screen = append([]string(nil), v.lines[:]...)
			if o.R != "" {
				v.send(map[string]any{"t": "shown", "n": v.nonce, "r": o.R})
			}
		}
	case "nope":
		var key int
		if json.Unmarshal(o.K, &key) == nil {
			v.nopes, v.nopeKey = v.nopes+1, key
		}
	case "bye":
		v.disconnect()
	}
}

func (v *VirtualPad) typeKeys(keys string, o order) {
	hold := o.E == "hold"
	if hold {
		// Released before the message came: there is nothing to hold for.
		if !v.pressed[o.C] {
			return
		}
		v.held[o.C] = keys
	}
	v.typed = append(v.typed, Typed{Keys: keys, Held: hold})
	if len(v.typed) > keepTyped {
		v.typed = v.typed[1:]
	}
}

func (v *VirtualPad) checkSilence(now time.Time) {
	if v.nonce != "" && now.Sub(v.heard) > silenceLimit {
		v.disconnect()
	}
}

// disconnect turns the lights off and lets go of every key.
func (v *VirtualPad) disconnect() {
	v.nonce, v.seq, v.inputs = "", 0, nil
	v.keys, v.tools, v.sel, v.tag = "", "", 0, ""
	v.lines, v.screen = [screenRows]string{}, nil
	clear(v.held)
}

// Press pushes a control down.
func (v *VirtualPad) Press(c engine.Control) error { return v.move(c, true) }

// Release lets a control go.
func (v *VirtualPad) Release(c engine.Control) error { return v.move(c, false) }

func (v *VirtualPad) move(c engine.Control, down bool) error {
	if !slices.Contains(Controls, c) {
		return fmt.Errorf("there is no control %q to press", c)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pressed[c] == down {
		return nil
	}
	event := engine.Up
	if down {
		event = engine.Down
		v.pressed[c] = true
	} else {
		delete(v.pressed, c)
		delete(v.held, c)
	}
	v.note(input{control: c, event: event})
	return nil
}

// Turn turns the knob: "kl" to the left, "kr" to the right.
func (v *VirtualPad) Turn(c engine.Control, steps int) error {
	if c != "kl" && c != "kr" {
		return fmt.Errorf("%q does not turn, use kl or kr", c)
	}
	if steps < 1 || steps > 100 {
		return fmt.Errorf("cannot turn %d steps", steps)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.note(input{control: c, event: engine.Turn, steps: steps})
	return nil
}

// note remembers an input for the companion. Without one it is lost, as on the
// real pad.
func (v *VirtualPad) note(in input) {
	now := time.Now()
	v.checkSilence(now)
	if v.nonce == "" {
		return
	}
	in.tag, in.at = v.tag, now
	v.inputs = append(v.inputs, in)
	v.wake()
}

// Unplug pulls the cable. Every read and write fails until Plug.
func (v *VirtualPad) Unplug() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.plugged, v.open = false, false
	v.disconnect()
	v.wake()
}

// Plug puts the cable back in, which starts the pad again.
func (v *VirtualPad) Plug() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.plugged, v.boot = true, newBoot()
}

// Restart starts the pad again while the port stays open.
func (v *VirtualPad) Restart() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.disconnect()
	v.boot, v.aliveAt = newBoot(), time.Time{}
	v.wake()
}

// Snapshot returns what the pad shows now.
func (v *VirtualPad) Snapshot() Snapshot {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.checkSilence(time.Now())
	s := Snapshot{
		Connected: v.nonce != "",
		Tag:       v.tag,
		Pressed:   slices.AppendSeq([]engine.Control{}, maps.Keys(v.pressed)),
		Holding:   slices.AppendSeq([]string{}, maps.Values(v.held)),
		Typed:     append([]Typed{}, v.typed...),
		Nopes:     v.nopes,
		NopeKey:   v.nopeKey,
	}
	slices.Sort(s.Pressed)
	slices.Sort(s.Holding)
	if v.opts.Screen {
		s.Screen = slices.Concat(v.screen, make([]string, screenRows-len(v.screen)))
	}
	for i := range s.Lights {
		light := &s.Lights[i]
		light.State = engine.StateNone
		if v.keys == "" || v.keys[i] == byte(engine.StateNone) {
			continue
		}
		light.State = engine.State(v.keys[i])
		light.Codex = v.tools[i] == 'x'
		light.Selected = v.sel == i+1
		if hex := v.colors[v.keys[i]]; hex != "" {
			light.Color = "#" + strings.ToLower(hex)
		}
	}
	return s
}
