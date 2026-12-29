package pad

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"agentdeck/internal/engine"
	"agentdeck/internal/wire"
)

const (
	protocol = 1
	maxLine  = 200 // longest message either way, newline included
	maxTag   = 32  // a longer request tag might not fit in every message
	maxAge   = time.Hour
)

// message is any line from the pad. Pointers mark the fields whose absence has
// to be told apart from zero.
type message struct {
	T string `json:"t"`
	N string `json:"n"`

	P      int    `json:"p"`
	Boot   string `json:"boot"`
	FW     string `json:"fw"`
	Screen int    `json:"screen"`
	Locked int    `json:"locked"`

	S   *int64 `json:"s"`
	C   string `json:"c"`
	E   string `json:"e"`
	D   int    `json:"d"`
	R   string `json:"r"`
	Age *int64 `json:"age"`
}

type hello struct {
	boot      string
	firmware  string
	hasScreen bool
	locked    bool
}

var errProtocol = errors.New("the pad's firmware does not match this version of agentdeck. Update both to the same version")

// readHello returns the hello in m. ok is false if m is something else.
func readHello(m message) (h hello, ok bool, err error) {
	if m.T != "hello" || m.Boot == "" {
		return hello{}, false, nil
	}
	if m.P != protocol {
		return hello{}, true, errProtocol
	}
	return hello{
		boot:      m.Boot,
		firmware:  ascii(m.FW),
		hasScreen: m.Screen != 0,
		locked:    m.Locked != 0,
	}, true, nil
}

var pressable = map[engine.Control]bool{
	"a1": true, "a2": true, "a3": true, "a4": true, "a5": true, "a6": true,
	"c1": true, "c2": true, "c3": true, "c4": true, "c5": true, "c6": true,
	"kp": true, "jp": true, "ju": true, "jd": true, "jl": true, "jr": true,
}

var turnable = map[engine.Control]bool{"kl": true, "kr": true}

// readInput checks an "in" message. waited is the time since its line was read.
func readInput(m message, waited time.Duration) (engine.Input, error) {
	in := engine.Input{Control: engine.Control(m.C), Kind: engine.InputKind(m.E), Tag: m.R}
	switch in.Kind {
	case engine.Down, engine.Up:
		if !pressable[in.Control] {
			return in, errors.New("unknown control")
		}
	case engine.Turn:
		if !turnable[in.Control] || m.D < 1 {
			return in, errors.New("bad turn")
		}
		in.Steps = m.D
	default:
		return in, errors.New("unknown event")
	}
	if m.Age == nil || *m.Age < 0 {
		return in, errors.New("no usable age")
	}
	// The limit keeps a huge number from wrapping round to a fresh press.
	in.Age = min(time.Duration(min(*m.Age, maxAge.Milliseconds()))*time.Millisecond+max(waited, 0), maxAge)
	return in, nil
}

type welcomeMsg struct {
	T string `json:"t"`
	P int    `json:"p"`
	N string `json:"n"`
}

type paletteMsg struct {
	T       string `json:"t"`
	N       string `json:"n"`
	Idle    string `json:"i"`
	Working string `json:"w"`
	Waiting string `json:"a"`
	Done    string `json:"d"`
	Error   string `json:"e"`
}

type stateMsg struct {
	T     string `json:"t"`
	N     string `json:"n"`
	Keys  string `json:"k"`
	Tools string `json:"m"`
	Sel   int    `json:"sel"`
	Tag   string `json:"r"`
}

type keyMsg struct {
	T       string `json:"t"`
	N       string `json:"n"`
	E       string `json:"e"`
	Codes   []int  `json:"k,omitempty"`
	Control string `json:"c,omitempty"`
}

type textMsg struct {
	T    string `json:"t"`
	N    string `json:"n"`
	Row  int    `json:"l"`
	Text string `json:"x"`
}

type showMsg struct {
	T   string `json:"t"`
	N   string `json:"n"`
	Tag string `json:"r"`
}

type nopeMsg struct {
	T   string `json:"t"`
	N   string `json:"n"`
	Key int    `json:"k"`
}

type byeMsg struct {
	T string `json:"t"`
	N string `json:"n"`
}

// encode returns v as one line for the pad.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("pad message: %w", err)
	}
	if b.Len() > maxLine {
		return nil, fmt.Errorf("pad message is %d bytes, the limit is %d", b.Len(), maxLine)
	}
	return b.Bytes(), nil
}

// stateOf turns a view into the message that sets all six lights.
func stateOf(nonce string, v engine.View) stateMsg {
	var keys, tools [engine.Keys]byte
	for i, k := range v.Keys {
		keys[i], tools[i] = byte(engine.StateNone), '-'
		switch k.State {
		case engine.StateIdle, engine.StateWorking, engine.StateAsking,
			engine.StateScreen, engine.StateDone, engine.StateError:
			keys[i] = byte(k.State)
		default:
			continue
		}
		switch k.Tool {
		case wire.Claude:
			tools[i] = 'c'
		case wire.Codex:
			tools[i] = 'x'
		}
	}
	m := stateMsg{T: "st", N: nonce, Keys: string(keys[:]), Tools: string(tools[:])}
	if v.Selected >= 1 && v.Selected <= engine.Keys {
		m.Sel = v.Selected
	}
	if v.Showing != nil {
		m.Tag = usableTag(v.Showing.Tag)
	}
	return m
}

// usableTag returns tag, or nothing if the pad could not carry it. Without a
// tag a press approves nothing.
func usableTag(tag string) string {
	if len(tag) > maxTag {
		return ""
	}
	for _, c := range []byte(tag) {
		if c <= ' ' || c > '~' || c == '"' || c == '\\' {
			return ""
		}
	}
	return tag
}
