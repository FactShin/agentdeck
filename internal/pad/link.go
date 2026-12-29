package pad

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"
)

// link is the time between one welcome and the end of that connection. The
// fields from live on are guarded by Pad.mu.
type link struct {
	pad   *Pad
	conn  *conn
	hello hello
	nonce string

	welcomed time.Time
	heard    time.Time // the last valid message
	seq      int64     // the last input, once counting is true
	counting bool

	live    bool // the pad has answered, so Connected was reported
	state   []byte
	stateAt time.Time
	screen  []byte
	drawn   string // the tag sent with screen, empty for a cut-off request
}

// newLink welcomes the pad. previous is the nonce of the connection before, so
// that messages left over from it can never match.
func newLink(p *Pad, c *conn, h hello, previous string) *link {
	now := time.Now()
	l := &link{pad: p, conn: c, hello: h, nonce: newNonce(previous), welcomed: now, heard: now}

	p.mu.Lock()
	defer p.mu.Unlock()
	palette := p.colors
	palette.N = l.nonce
	c.out.clear()
	for _, m := range []any{welcomeMsg{T: "welcome", P: protocol, N: l.nonce}, palette} {
		if data, err := encode(m); err == nil {
			c.out.put(kindOnce, data, now)
		}
	}
	p.link = l
	l.publish(now, true)
	return l
}

func newNonce(previous string) string {
	for {
		var b [2]byte
		rand.Read(b[:]) // never fails, it would end the program instead
		if n := hex.EncodeToString(b[:]); n != previous {
			return n
		}
	}
}

// run serves the connection. It returns the new hello if the pad restarted, and
// otherwise the reason the connection ended.
func (l *link) run(ctx context.Context) (hello, error) {
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if data, err := encode(byeMsg{T: "bye", N: l.nonce}); err == nil {
				l.conn.goodbye(data)
			}
			return hello{}, errStopping
		case in, ok := <-l.conn.lines:
			if !ok {
				return hello{}, errUnplug
			}
			// Checked here too: after the computer slept, an old line may
			// be read before the next tick.
			if overdue(l.heard, in.at) {
				return hello{}, errSilent
			}
			if h, again, err := l.handle(in); again || err != nil {
				return h, err
			}
		case <-tick.C:
			now := time.Now()
			if overdue(l.heard, now) && len(l.conn.lines) == 0 {
				return hello{}, errSilent
			}
			if l.conn.out.stuck(now) > writeLimit {
				return hello{}, errStuck
			}
			l.pad.mu.Lock()
			l.publish(now, now.Sub(l.stateAt) >= stateEvery)
			l.pad.mu.Unlock()
		}
	}
}

// handle acts on one line. again is true if the pad started over.
func (l *link) handle(in line) (h hello, again bool, err error) {
	var m message
	if json.Unmarshal(in.text, &m) != nil {
		return hello{}, false, nil
	}
	if h, ok, err := readHello(m); ok {
		// The pad repeats its hello until it reads the welcome, so the same
		// one right after the welcome is only a leftover.
		if err == nil && h.boot == l.hello.boot && in.at.Sub(l.welcomed) < helloLeftover {
			return hello{}, false, nil
		}
		return h, err == nil, err
	}
	if m.N != l.nonce {
		return hello{}, false, nil
	}

	if m.T == "in" {
		if m.S == nil || l.counting && *m.S <= l.seq {
			return hello{}, false, nil
		}
		gap := l.counting && *m.S != l.seq+1
		l.seq, l.counting = *m.S, true
		l.alive(in.at)
		if gap {
			// What went missing may have changed what this one means.
			l.pad.mu.Lock()
			l.pad.status.Gaps++
			l.pad.mu.Unlock()
			l.pad.opts.OnEvent(InputLost{})
			return hello{}, false, nil
		}
		now := time.Now()
		if input, err := readInput(m, now.Sub(in.at)); err == nil {
			l.pad.opts.OnEvent(Input{Input: input, At: now})
		}
		return hello{}, false, nil
	}

	l.alive(in.at)
	if m.T == "shown" && m.R != "" && m.R == l.complete() {
		l.pad.opts.OnEvent(Shown{Tag: m.R})
	}
	return hello{}, false, nil
}

// complete returns the tag of the request the pad's screen holds in full.
func (l *link) complete() string {
	l.pad.mu.Lock()
	defer l.pad.mu.Unlock()
	return l.drawn
}

// alive notes a valid message. The first one proves that the pad got the
// welcome.
func (l *link) alive(at time.Time) {
	l.heard = at
	if l.live {
		return
	}
	simulated := false
	if s, ok := l.conn.port.(interface{ Simulated() bool }); ok {
		simulated = s.Simulated()
	}
	p := l.pad
	p.mu.Lock()
	l.live = true
	p.status = Status{
		Connected: true,
		Port:      l.conn.port.Name(),
		Firmware:  l.hello.firmware,
		HasScreen: l.hello.hasScreen,
		Locked:    l.hello.locked,
		Simulated: simulated,
	}
	p.mu.Unlock()
	p.opts.OnEvent(Connected{
		HasScreen: l.hello.hasScreen,
		Locked:    l.hello.locked,
		Firmware:  l.hello.firmware,
		Simulated: simulated,
	})
}

// publish sends the lights and the screen if they changed. With repeat set it
// sends the lights anyway, which tells the pad that agentdeck is still there.
// The caller holds Pad.mu.
func (l *link) publish(now time.Time, repeat bool) {
	state, err := encode(stateOf(l.nonce, l.pad.view))
	if err == nil && (repeat || !bytes.Equal(state, l.state)) {
		l.state, l.stateAt = state, now
		l.conn.out.put(kindState, state, now)
	}
	if !l.hello.hasScreen {
		return
	}
	rows, tag := layout(l.pad.view, now)
	screen, err := drawing(l.nonce, rows, tag)
	if err != nil || bytes.Equal(screen, l.screen) {
		return
	}
	l.screen, l.drawn = screen, tag
	l.conn.out.put(kindScreen, screen, now)
}

// drawing is the whole screen as one block, so a newer one never mixes with it.
func drawing(nonce string, rows []string, tag string) ([]byte, error) {
	var b bytes.Buffer
	for i, text := range rows {
		data, err := encode(textMsg{T: "txt", N: nonce, Row: i, Text: text})
		if err != nil {
			return nil, err
		}
		b.Write(data)
	}
	data, err := encode(showMsg{T: "show", N: nonce, Tag: tag})
	if err != nil {
		return nil, err
	}
	b.Write(data)
	return b.Bytes(), nil
}
